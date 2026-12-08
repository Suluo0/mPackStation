package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCatalogBatchYieldsAndPreservesEarlierCommitsOnFailure(t *testing.T) {
	for _, stop := range []string{"sql failure", "canceled"} {
		t.Run(stop, func(t *testing.T) {
			f := newProjectJournalFixture(t, true)
			if _, err := f.db.Exec(`CREATE TABLE batch_budget_probe(id INTEGER PRIMARY KEY)`); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			clock := time.Unix(0, 0)
			writer := catalogBatchWriter{repo: f.repo, ctx: ctx, now: func() time.Time {
				clock = clock.Add(catalogBatchWriteTime + time.Millisecond)
				return clock
			}}
			if err := writer.exec(`INSERT INTO batch_budget_probe VALUES(?)`, 1); err != nil {
				t.Fatal(err)
			}
			expected := errors.New("batch failed")
			if err := writer.add(func(tx *Repository) error {
				if _, err := tx.db.ExecContext(ctx, `INSERT INTO batch_budget_probe VALUES(2)`); err != nil {
					return err
				}
				if stop == "canceled" {
					cancel()
					return ctx.Err()
				}
				return expected
			}); err != nil {
				t.Fatal(err)
			}
			if stop == "canceled" {
				expected = context.Canceled
			}
			if err := writer.flush(); !errors.Is(err, expected) {
				t.Fatalf("flush error %v, want %v", err, expected)
			}
			var count, id int
			if err := f.db.QueryRow(`SELECT count(*),coalesce(max(id),0) FROM batch_budget_probe`).Scan(&count, &id); err != nil || count != 1 || id != 1 {
				t.Fatalf("earlier timed chunk must commit; failing chunk must roll back: %d/%d, %v", count, id, err)
			}
			if len(writer.pending) != 0 || writer.pendingBytes != 0 {
				t.Fatal("failed flush retained pending payload")
			}
		})
	}
}

func TestCatalogBatchLargePayloadCommitsAlone(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	if _, err := f.db.Exec(`CREATE TABLE batch_budget_probe(id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	writer := catalogBatchWriter{repo: f.repo, ctx: context.Background()}
	if err := writer.exec(`INSERT INTO batch_budget_probe VALUES(?)`, 1); err != nil {
		t.Fatal(err)
	}
	expected := errors.New("large payload failed")
	if err := writer.addSized(catalogBatchPayloadBytes, func(tx *Repository) error {
		_, err := tx.db.ExecContext(writer.ctx, `INSERT INTO batch_budget_probe VALUES(2)`)
		if err != nil {
			return err
		}
		return expected
	}); !errors.Is(err, expected) {
		t.Fatal("oversized operation must flush and report its error", err)
	}
	var count, id int
	if err := f.db.QueryRow(`SELECT count(*),coalesce(max(id),0) FROM batch_budget_probe`).Scan(&count, &id); err != nil || count != 1 || id != 1 {
		t.Fatalf("large payload shared the previous transaction: %d/%d, %v", count, id, err)
	}
}
