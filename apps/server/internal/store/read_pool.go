package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"mpackstation/internal/platform"
)

// OpenReadOnly opens bounded WAL readers for the existing canonical database.
// It neither creates files nor migrates schema; SQLite rejects every write.
func OpenReadOnly(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	filePath := filepath.ToSlash(abs)
	if !strings.HasPrefix(filePath, "/") {
		filePath = "/" + filePath
	}
	uri := url.URL{Scheme: "file", Path: filePath}
	db, err := sql.Open("sqlite", uri.String()+"?mode=ro&_pragma=query_only(1)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	if err := db.PingContext(context.Background()); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open read-only database: %w", err)
	}
	return db, nil
}

type readWriteDatabase struct{ writer, reader *sql.DB }

func (d *readWriteDatabase) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return d.writer.ExecContext(ctx, q, args...)
}
func (d *readWriteDatabase) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return d.reader.QueryContext(ctx, q, args...)
}
func (d *readWriteDatabase) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return d.reader.QueryRowContext(ctx, q, args...)
}

// NewRepositoryWithReader routes standalone reads to a read-only connection.
// Write transactions retain their own reads, preserving read-your-own-writes.
// The sealing box is the process default installed by composition, so the
// reader view decrypts exactly what the writer view sealed (B-13).
func NewRepositoryWithReader(writer, reader *sql.DB) *Repository {
	return NewRepositoryWithReaderAndSecrets(writer, reader, nil)
}

// NewRepositoryWithReaderAndSecrets composes the read-routed view with an
// explicit sealing box. Composition passes the box it owns; a nil box resolves
// the installed process default.
func NewRepositoryWithReaderAndSecrets(writer, reader *sql.DB, box *platform.SecretBox) *Repository {
	if reader == nil {
		return newRepository(writer, box)
	}
	return newRepository(&readWriteDatabase{writer: writer, reader: reader}, box)
}

func (r *Repository) writerDatabase() *sql.DB {
	switch db := r.db.(type) {
	case *sql.DB:
		return db
	case *readWriteDatabase:
		return db.writer
	}
	return nil
}

// WithReadTx takes one committed snapshot without occupying the write pool.
// Calls already inside a transaction keep that transaction's snapshot.
func (r *Repository) WithReadTx(ctx context.Context, fn func(*Repository) error) error {
	if _, nested := r.db.(*sql.Tx); nested {
		return r.WithTx(ctx, fn)
	}
	db := r.writerDatabase()
	if routed, ok := r.db.(*readWriteDatabase); ok {
		db = routed.reader
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(r.withExecutor(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
