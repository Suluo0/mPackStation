package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// docs/active/api/project-files.md prerequisite 4: the change list carries a total counting this
// pack's pending rows. "pending" here is the absence of a newer same-path verdict, not index
// readiness — PublishFile attaches a parse_run_id to a row and leaves it pending
// (project_file_parse.go:133), and no production path ever writes "indexed". These tests pin that
// reading: superseded evidence and another pack's rows stay out of the count.

// seedChangeRow writes one finished operation and the change row it produced, the way a completed
// save leaves them. The operation id is the caller's because a test needs more than one.
func seedChangeRow(t *testing.T, db *sql.DB, packID, rootID, operationID, path, content string) {
	t.Helper()
	ctx := context.Background()
	revision := projectFingerprint(content)
	fileID := NewScopedID("file", revision, "")
	intent, err := json.Marshal(resourcefs.WriteOperation{ID: operationID, Path: path, After: revision, Size: int64(len(content)), Mode: 0o644})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []struct {
		query string
		Args  []any
	}{
		{`INSERT INTO file_objects(id,sha256,size_bytes,created_at) VALUES(?,?,?,111)`, []any{fileID, revision, len(content)}},
		{`INSERT INTO project_file_operations(pack_id,root_id,id,path,path_key,intent,status,created_at,completed_at) VALUES(?,?,?,?,?,?, 'complete',111,111)`, []any{packID, rootID, operationID, path, strings.ToLower(path), string(intent)}},
		{`INSERT INTO project_file_changes(pack_id,root_id,operation_id,path,before_sha256,file_id,created_at) VALUES(?,?,?,?, '',?,111)`, []any{packID, rootID, operationID, path, fileID}},
	} {
		if _, err = db.ExecContext(ctx, statement.query, statement.Args...); err != nil {
			t.Fatalf("seed %s: %v", statement.query, err)
		}
	}
}

func TestCountPendingProjectFileChangesCountsOnePacksPendingRows(t *testing.T) {
	f := newProjectJournalFixture(t, true)
	ctx := context.Background()
	if err := f.repo.CreatePack(ctx, PackRecord{ID: "other-pack", Name: "Other", Status: "active", CreatedAt: 1, UpdatedAt: 1, LastEditedAt: 1}, PackVersionRecord{ID: "other-version", PackID: "other-pack", Version: "1.0.0", Channel: "draft", Source: "manual", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.SetPackInstanceDir(ctx, "other-pack", f.directory); err != nil {
		t.Fatal(err)
	}
	// project_roots is keyed by (pack_id,directory) with no cross-pack uniqueness, so the second
	// pack legitimately points at the same directory.
	if err := f.repo.RegisterProjectRoot(ctx, ProjectRootRecord{PackID: "other-pack", ID: "instance", Directory: f.directory, Writable: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	seedChangeRow(t, f.db, "journal-pack", "instance", "op-1", "a.json", "first")
	seedChangeRow(t, f.db, "journal-pack", "instance", "op-2", "b.json", "second")
	seedChangeRow(t, f.db, "other-pack", "instance", "op-3", "c.json", "third")

	pending, err := f.repo.CountPendingProjectFileChanges(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if pending != 2 {
		t.Fatalf("pending = %d, want this pack's two rows", pending)
	}
	// Removal evidence is retained, so a superseded row stops being backlog while it stays in the
	// sequence a consumer can still read.
	if _, err = f.db.ExecContext(ctx, `UPDATE project_file_changes SET status='superseded' WHERE pack_id='journal-pack' AND operation_id='op-2'`); err != nil {
		t.Fatal(err)
	}
	pending, err = f.repo.CountPendingProjectFileChanges(ctx, "journal-pack")
	if err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("pending = %d after superseding one row, want 1", pending)
	}
	changes, err := f.repo.ListProjectFileChanges(ctx, "journal-pack", 0, 60)
	if err != nil || len(changes) != 2 {
		t.Fatalf("the sequence lost a superseded row: %d rows: %v", len(changes), err)
	}
	// The total belongs to the pack, not to the window: a cursor that hides one row from the page
	// still reports the same backlog.
	changes, err = f.repo.ListProjectFileChanges(ctx, "journal-pack", changes[0].Sequence, 60)
	if err != nil || len(changes) != 1 {
		t.Fatalf("paged changes = %d: %v", len(changes), err)
	}
	kept, err := f.repo.CountPendingProjectFileChanges(ctx, "journal-pack")
	if err != nil || kept != 1 {
		t.Fatalf("pending after paging = %d: %v", kept, err)
	}
	// Another pack's backlog is not this pack's.
	other, err := f.repo.CountPendingProjectFileChanges(ctx, "other-pack")
	if err != nil || other != 1 {
		t.Fatalf("other pack pending = %d: %v", other, err)
	}
	// A pack with no rows answers zero, which is the same shape the sequence reader gives: neither
	// one invents a missing pack.
	none, err := f.repo.CountPendingProjectFileChanges(ctx, "absent-pack")
	if err != nil || none != 0 {
		t.Fatalf("absent pack pending = %d: %v", none, err)
	}
	if _, err = f.repo.CountPendingProjectFileChanges(ctx, ""); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty pack id = %v, want ErrInvalidArgument", err)
	}
}
