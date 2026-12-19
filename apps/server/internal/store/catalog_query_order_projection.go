package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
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
	// Sorting one bounded run by the TEMP primary key keeps adjacent writes
	// on the same pages. Keep the global ordering and final copy in SQLite
	// so the Go buffer does not scale with the number of languages or mods.
	type stageRow struct {
		id, locale string
		order      []byte
	}
	const runRows = 32768
	var run []stageRow
	var runBytes int64
	flushRun := func() error {
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		slices.SortFunc(run, func(a, b stageRow) int {
			if cmp := strings.Compare(a.locale, b.locale); cmp != 0 {
				return cmp
			}
			if cmp := bytes.Compare(a.order, b.order); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.id, b.id)
		})
		for _, row := range run {
			if err := w.exec("INSERT INTO temp."+stage+"(key_id,locale,name_order) VALUES(?,?,?)", row.id, row.locale, row.order); err != nil {
				return err
			}
		}
		clear(run)
		run = run[:0]
		runBytes = 0
		return nil
	}
	// Learn languages while reading actual per-key translations. A separate
	// DISTINCT used to scan every name and every missing resource/language pair
	// was visited again below, even though sparse storage never writes it.
	seenLocales := map[string]bool{}
	last := ""
	for {
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		rows, err := w.repo.db.QueryContext(w.ctx, `SELECT key_id,resource_id FROM catalog_query_entries WHERE pack_id=? AND generation_id=? AND term_owner IS NULL AND key_id>? ORDER BY key_id LIMIT 64`, pack, generation, last)
		if err != nil {
			return err
		}
		type entry struct {
			key, id string
			names   map[string]string
		}
		entries := []entry{}
		positions := map[string]int{}
		for rows.Next() {
			var item entry
			if err = rows.Scan(&item.key, &item.id); err != nil {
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
			if err := flushRun(); err != nil {
				return err
			}
			return w.copyNameOrderStage(stage, pack, generation)
		}
		// The publisher already owns immutable translations. Do not read
		// the large FTS payload table a second time merely to sort labels.
		// Standalone re-projection still loads the bounded SQL window.
		if w.terms.byKey != nil {
			bytes := 0
			for _, item := range entries {
				for _, name := range w.terms.byKey[item.key] {
					if name.Name == "" {
						continue
					}
					bytes += len(item.key) + len(name.Locale) + len(name.Name)
					if bytes > 8*1024*1024 {
						return ErrCatalogQueryTooLarge
					}
					item.names[name.Locale] = name.Name
				}
			}
		} else {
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

		}
		// Close readers before flushing writes: the publisher must also work with
		// a single SQL connection and may not hold a read cursor across its tx.
		for _, item := range entries {
			fallback := item.names["en_us"]
			if fallback == "" {
				fallback = item.id
			}
			cache := map[string][]byte{}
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
					key = w.sorter.NameKeyBytes(value)
					cache[value] = key
				}
				weight := int64(64 + len(item.key) + len(locale) + cap(key))
				if len(run) >= runRows || runBytes+weight > catalogBatchPayloadBytes {
					if err := flushRun(); err != nil {
						return err
					}
				}
				run = append(run, stageRow{item.key, locale, key})
				runBytes += weight
			}
		}
		// The private TEMP table maintains copy order as each bounded batch arrives.
		last = entries[len(entries)-1].key
	}
}

const catalogNameOrderStageColumns = "locale,name_order,key_id"

func catalogNameOrderStageSQL(stage string) string {
	return "CREATE TEMP TABLE " + stage + ` (
		locale TEXT NOT NULL,
		name_order BLOB NOT NULL, key_id TEXT NOT NULL,
		PRIMARY KEY (` + catalogNameOrderStageColumns + `)) WITHOUT ROWID`
}

func catalogNameOrderWindowSQL(stage string) string {
	return " FROM temp." + stage + " WHERE (" + catalogNameOrderStageColumns + ")>(?,?,?) ORDER BY " + catalogNameOrderStageColumns + " LIMIT ?"
}

// Use the existing entry key to recover immutable metadata as each compact
// window is copied. Hex restores the durable TEXT key's bytewise ordering.
func catalogNameOrderCopySQL(window string) string {
	return `INSERT INTO main.catalog_query_name_orders(pack_id,generation_id,key_id,locale,kind,registry,name_order,base_order)
		SELECT q.pack_id,q.generation_id,n.key_id,n.locale,q.kind,q.registry,lower(hex(n.name_order)),q.sort_key
		FROM (SELECT ` + catalogNameOrderStageColumns + window + `) n
		CROSS JOIN catalog_query_entries q WHERE q.pack_id=? AND q.generation_id=? AND q.key_id=n.key_id`
}

// The TEMP B-tree maintains its order incrementally. The single canonical
// writer is returned to the pool between bounded copies and can serve edits
// while this generation waits at a checkpoint.
func (w *catalogBatchWriter) copyNameOrderStage(stage, pack, generation string) error {
	if err := w.flush(); err != nil {
		return err
	}
	var locale, key string
	name := []byte{}
	window := catalogNameOrderWindowSQL(stage)
	insert := catalogNameOrderCopySQL(window)
	for {
		if err := workgate.Checkpoint(w.ctx); err != nil {
			return err
		}
		args := []any{locale, name, key, catalogNameOrderCopyBatch}
		// SQLite can walk the indexed window without decoding and returning
		// every row to Go just to retain the final composite key.
		cursorArgs := []any{locale, name, key, 1, catalogNameOrderCopyBatch - 1}
		err := w.repo.db.QueryRowContext(w.ctx, "SELECT "+catalogNameOrderStageColumns+window+" OFFSET ?", cursorArgs...).Scan(&locale, &name, &key)
		count := catalogNameOrderCopyBatch
		if errors.Is(err, sql.ErrNoRows) {
			err = w.repo.db.QueryRowContext(w.ctx, "SELECT count(*) FROM (SELECT 1"+window+")", args...).Scan(&count)
		}
		if err != nil || count == 0 {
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
			result, err := tx.db.ExecContext(w.ctx, insert, append(args, pack, generation)...)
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
