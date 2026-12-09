package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"mpackstation/internal/workgate"
)

const catalogNameOrderCopyBatch = 2048

var catalogNameOrderStageSequence atomic.Uint64

// Name ordering includes the same requested-language/en_us/ID fallback as the
// summary. Preparing it in bounded publisher batches enables an indexed seek.
// The empty locale is the fallback for languages absent from the generation.
func (w *catalogBatchWriter) queryNameOrders(pack, generation string) error {
	if err := w.flush(); err != nil {
		return err
	}
	pool := w.repo.writerDatabase()
	repo := w.repo
	defer func() { w.repo = repo }()
	if pool.Stats().MaxOpenConnections == 1 {
		// The configured writer owns one long-lived connection. Bypass read
		// routing for TEMP work, but return the writer to the pool between the
		// same bounded transactions so interactive writes can still proceed.
		w.repo = repo.withExecutor(pool)
	} else {
		// With multiple possible writers, TEMP must stay on a leased physical
		// connection. Other work can use the remaining pool connections.
		conn, err := pool.Conn(w.ctx)
		if err != nil {
			return err
		}
		defer conn.Close()
		w.repo = repo.withExecutor(conn)
	}
	return w.stageNameOrders(pack, generation)
}

func (w *catalogBatchWriter) stageNameOrders(pack, generation string) error {
	stage := fmt.Sprintf("catalog_name_orders_%x", catalogNameOrderStageSequence.Add(1))
	if _, err := w.repo.db.ExecContext(w.ctx, catalogNameOrderStageSQL(stage)); err != nil {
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
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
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
			return w.copyNameOrderStage(stage, pack, generation)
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
				if err = w.exec(`INSERT INTO `+"temp."+stage+`(key_id,locale,kind,registry,name_order,base_order) VALUES(?,?,?,?,?,?)`, item.key, locale, item.kind, item.registry, key, item.base); err != nil {
					return err
				}
			}
		}
		// The private TEMP table maintains copy order as each bounded batch arrives.
		last = entries[len(entries)-1].key
	}
}

const catalogNameOrderColumns = "locale,kind,registry,name_order,base_order,key_id"

func catalogNameOrderStageSQL(stage string) string {
	return "CREATE TEMP TABLE " + stage + ` (
		locale TEXT NOT NULL, kind TEXT NOT NULL, registry TEXT NOT NULL,
		name_order TEXT NOT NULL, base_order TEXT NOT NULL, key_id TEXT NOT NULL,
		PRIMARY KEY (` + catalogNameOrderColumns + `)) WITHOUT ROWID`
}

func catalogNameOrderWindowSQL(stage string) string {
	return " FROM temp." + stage + " WHERE (" + catalogNameOrderColumns + ")>(?,?,?,?,?,?) ORDER BY " + catalogNameOrderColumns + " LIMIT ?"
}

// The TEMP B-tree maintains its order incrementally. The single canonical
// writer is returned to the pool between bounded copies and can serve edits
// while this generation waits at a checkpoint.
func (w *catalogBatchWriter) copyNameOrderStage(stage, pack, generation string) error {
	if err := w.flush(); err != nil {
		return err
	}
	var cursor [6]string
	window := catalogNameOrderWindowSQL(stage)
	const insert = "INSERT INTO main.catalog_query_name_orders(pack_id,generation_id," + catalogNameOrderColumns + ") SELECT ?,?," + catalogNameOrderColumns
	for {
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		args := []any{cursor[0], cursor[1], cursor[2], cursor[3], cursor[4], cursor[5], catalogNameOrderCopyBatch}
		rows, err := w.repo.db.QueryContext(w.ctx, "SELECT "+catalogNameOrderColumns+window, args...)
		if err != nil {
			return err
		}
		count := 0
		for rows.Next() {
			if err := rows.Scan(&cursor[0], &cursor[1], &cursor[2], &cursor[3], &cursor[4], &cursor[5]); err != nil {
				rows.Close()
				return err
			}
			count++
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil || count == 0 {
			return err
		}
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		transactionAt := time.Now()
		var writeDuration time.Duration
		err = w.repo.WithTx(w.ctx, func(tx *Repository) error {
			writeAt := time.Now()
			defer func() { writeDuration = time.Since(writeAt) }()
			result, err := tx.db.ExecContext(w.ctx, insert+window, append([]any{pack, generation}, args...)...)
			w.metrics.Statements++
			if err != nil {
				return err
			}
			copied, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if copied != int64(count) {
				return fmt.Errorf("name order stage copied %d rows instead of %d", copied, count)
			}
			if err := w.ctx.Err(); err != nil {
				return err
			}
			w.metrics.Operations += copied
			return nil
		})
		w.metrics.WriteTime += writeDuration
		w.metrics.CommitTime += time.Since(transactionAt) - writeDuration
		w.metrics.Transactions++
		if err != nil || count < catalogNameOrderCopyBatch {
			return err
		}
	}
}
