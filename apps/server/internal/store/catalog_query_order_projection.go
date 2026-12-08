package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

const catalogNameOrderCopyBatch = 512

var catalogNameOrderStageSequence atomic.Uint64

// Name ordering includes the same requested-language/en_us/ID fallback as the
// summary. Preparing it in bounded publisher batches enables an indexed seek.
// The empty locale is the fallback for languages absent from the generation.
func (w *catalogBatchWriter) queryNameOrders(pack, generation string) error {
	stage := fmt.Sprintf("catalog_name_orders_%x", catalogNameOrderStageSequence.Add(1))
	if _, err := w.repo.db.ExecContext(w.ctx, "CREATE TEMP TABLE "+stage+` AS SELECT pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order FROM main.catalog_query_name_orders WHERE 0`); err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(w.ctx), 2*time.Second)
		defer cancel()
		_, _ = w.repo.db.ExecContext(cleanupCtx, "DROP TABLE IF EXISTS temp."+stage)
	}()
	// Learn languages while reading actual per-key translations. A separate
	// DISTINCT used to scan every name and every missing resource/language pair
	// was visited again below, even though sparse storage never writes it.
	seenLocales := map[string]bool{}
	last := ""
	for {
		rows, err := w.repo.db.QueryContext(w.ctx, `SELECT key_id,resource_id,kind,registry,sort_key FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND key_id>? ORDER BY key_id LIMIT 64`, pack, generation, last)
		if err != nil {
			return err
		}
		type entry struct {
			key, id, kind, registry, base string
			names                         map[string]string
		}
		entries := []entry{}
		positions := map[string]int{}
		for rows.Next() {
			var item entry
			if err = rows.Scan(&item.key, &item.id, &item.kind, &item.registry, &item.base); err != nil {
				rows.Close()
				return err
			}
			item.names = map[string]string{}
			positions[item.key] = len(entries)
			entries = append(entries, item)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		if len(entries) == 0 {
			return w.copyNameOrderStage(stage)
		}
		args := []any{pack, generation}
		holders := make([]string, len(entries))
		for i, item := range entries {
			holders[i] = "?"
			args = append(args, item.key)
		}
		rows, err = w.repo.db.QueryContext(w.ctx, `SELECT key_id,locale,value FROM catalog_query_terms WHERE pack_id=? AND generation_id=? AND role='name' AND key_id IN (`+strings.Join(holders, ",")+`)`, args...)
		if err != nil {
			return err
		}
		bytes := 0
		for rows.Next() {
			var key, locale, value string
			if err = rows.Scan(&key, &locale, &value); err != nil {
				rows.Close()
				return err
			}
			bytes += len(value) + len(locale) + len(key)
			if bytes > 8*1024*1024 {
				rows.Close()
				return ErrCatalogQueryTooLarge
			}
			entries[positions[key]].names[locale] = value
			if locale != "" {
				seenLocales[locale] = true
				if len(seenLocales) > 256 {
					rows.Close()
					return ErrCatalogQueryTooLarge
				}
			}
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		// Close readers before flushing writes: the publisher must also work with
		// a single SQL connection and may not hold a read cursor across its tx.
		for _, item := range entries {
			fallback := item.names["en_us"]
			if fallback == "" {
				fallback = item.id
			}
			cache := map[string]string{}
			locales := []string{""}
			for locale := range item.names {
				if locale != "" {
					locales = append(locales, locale)
				}
			}
			sort.Strings(locales)
			for _, locale := range locales {
				value := item.names[locale]
				if value == "" {
					value = fallback
				}
				// The empty locale holds the shared en_us/ID fallback. A missing
				// translation or an identical value needs no per-language copy.
				if locale != "" && value == fallback {
					continue
				}
				key, ok := cache[value]
				if !ok {
					key = w.sorter.NameKey(value)
					cache[value] = key
				}
				if err = w.exec(`INSERT INTO `+"temp."+stage+`(pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order) VALUES(?,?,?,?,?,?,?,?)`, pack, generation, item.key, locale, item.kind, item.registry, key, item.base); err != nil {
					return err
				}
			}
		}
		// Sparse rows are first written to the private, unindexed TEMP table. Main
		// table indexes are populated later in key order, avoiding hash-order
		// random writes across the three persistent name-order indexes.
		last = entries[len(entries)-1].key
	}
}

// copyNameOrderStage builds one private ordering index, then copies sorted
// keyset windows into the constrained main table in short transactions.
func (w *catalogBatchWriter) copyNameOrderStage(stage string) error {
	if err := w.flush(); err != nil {
		return err
	}
	if _, err := w.repo.db.ExecContext(w.ctx, `CREATE INDEX temp.`+stage+`_order ON `+stage+`(locale,kind,registry,name_order,base_order,key_id)`); err != nil {
		return err
	}
	var lastLocale, lastKind, lastRegistry, lastName, lastBase, lastKey string
	hasLast := false
	for {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		batchCount := 0
		transactionAt := time.Now()
		var writeDuration time.Duration
		err := w.repo.WithTx(w.ctx, func(tx *Repository) error {
			writeAt := time.Now()
			defer func() { writeDuration = time.Since(writeAt) }()
			lowerLocale, lowerKind, lowerRegistry, lowerName, lowerBase, lowerKey := lastLocale, lastKind, lastRegistry, lastName, lastBase, lastKey
			predicate := ""
			args := []any{}
			if hasLast {
				predicate = `WHERE (locale,kind,registry,name_order,base_order,key_id)>(?,?,?,?,?,?)`
				args = append(args, lastLocale, lastKind, lastRegistry, lastName, lastBase, lastKey)
			}
			rows, err := tx.db.QueryContext(w.ctx, `SELECT locale,kind,registry,name_order,base_order,key_id FROM temp.`+stage+` `+predicate+` ORDER BY locale,kind,registry,name_order,base_order,key_id LIMIT ?`, append(args, catalogNameOrderCopyBatch)...)
			if err != nil {
				return err
			}
			count := 0
			for rows.Next() {
				if err := rows.Scan(&lastLocale, &lastKind, &lastRegistry, &lastName, &lastBase, &lastKey); err != nil {
					rows.Close()
					return err
				}
				count++
			}
			if err := errors.Join(rows.Err(), rows.Close()); err != nil {
				return err
			}
			if count == 0 {
				return nil
			}
			insertPredicate := `(locale,kind,registry,name_order,base_order,key_id)<=(?,?,?,?,?,?)`
			insertArgs := []any{lastLocale, lastKind, lastRegistry, lastName, lastBase, lastKey}
			if hasLast {
				insertPredicate = `(locale,kind,registry,name_order,base_order,key_id)>(?,?,?,?,?,?) AND ` + insertPredicate
				insertArgs = append([]any{lowerLocale, lowerKind, lowerRegistry, lowerName, lowerBase, lowerKey}, insertArgs...)
			}
			result, err := tx.db.ExecContext(w.ctx, `INSERT INTO main.catalog_query_name_orders(pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order) SELECT pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order FROM temp.`+stage+` WHERE `+insertPredicate+` ORDER BY locale,kind,registry,name_order,base_order,key_id`, insertArgs...)
			w.metrics.Statements++
			if err != nil {
				return err
			}
			copied, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if copied != int64(count) {
				return fmt.Errorf("name order stage copied %d of %d rows", copied, count)
			}
			if err := w.ctx.Err(); err != nil {
				return err
			}
			w.metrics.Operations += copied
			batchCount = count
			hasLast = true
			return nil
		})
		// Keep the same writer metrics as flush: callback time covers bounded
		// select/INSERT work; the remainder covers transaction start, writer wait,
		// and finalization/commit (currently exposed together as CommitTime).
		w.metrics.WriteTime += writeDuration
		w.metrics.CommitTime += time.Since(transactionAt) - writeDuration
		w.metrics.Transactions++
		if err != nil {
			return err
		}
		if batchCount == 0 {
			return nil
		}
	}
}
