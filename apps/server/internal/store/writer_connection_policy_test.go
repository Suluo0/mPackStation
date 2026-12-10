package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"testing"
)

func TestWriterPageCacheAndDurabilitySurviveConnectionReplacement(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "writer-policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, phase := range []string{"initial", "replacement"} {
		conn, err := db.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for pragma, want := range map[string]int{"cache_size": -writerPageCacheKiB, "temp.cache_size": -writerTempPageCacheKiB, "wal_autocheckpoint": writerWALCheckpointPages, "foreign_keys": 1, "synchronous": 1, "busy_timeout": 5000} {
			var value int
			if err = conn.QueryRowContext(context.Background(), "PRAGMA "+pragma).Scan(&value); err != nil || value != want {
				t.Errorf("%s %s=%d, want %d: %v", phase, pragma, value, want, err)
			}
		}
		var mode string
		if err = conn.QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
			conn.Close()
			t.Fatalf("%s journal_mode=%s: %v", phase, mode, err)
		}
		if phase == "initial" {
			// SQL cancellation or a driver error can retire a pooled connection.
			// The next connection must use the same policy without another Open.
			if err = conn.Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(err, driver.ErrBadConn) {
				conn.Close()
				t.Fatal(err)
			}
		}
		conn.Close()
	}
}
