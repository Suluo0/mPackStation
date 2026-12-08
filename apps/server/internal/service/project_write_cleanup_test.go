package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/store"
)

func TestCompletedProjectWriteCleanupRetriesWithoutApplyingAgain(t *testing.T) {
	db, a, _, _ := newP7Fixture(t)
	defer db.Close()
	now := time.Unix(1700000000, 0)
	a.now = func() time.Time { return now }
	ctx := context.Background()
	pack, rootID, directory, root, project := bindProjectPack(t, a, "Pending cleanup")
	initial, err := project.Save(ctx, "initial", "config.json", "", []byte("before"))
	if err != nil {
		t.Fatal(err)
	}
	journal, err := store.NewProjectFileJournal(a.repo, pack, rootID, a.now)
	if err != nil {
		t.Fatal(err)
	}
	op, err := root.PrepareWrite(ctx, "committed", "config.json", initial.Revision, []byte("after"))
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Prepare(ctx, rootID, op); err != nil {
		t.Fatal(err)
	}
	written, err := root.ApplyWrite(ctx, op)
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Complete(ctx, rootID, op, written); err != nil {
		t.Fatal(err)
	}
	other, err := root.PrepareWrite(ctx, "pending", "other.json", "", []byte("pending"))
	if err != nil {
		t.Fatal(err)
	}
	if err := journal.Prepare(ctx, rootID, other); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(directory, strings.TrimSuffix(op.Temp, ".tmp")+".apply")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	// A reserved-looking directory is still a directory, and this cleanup only
	// owns files. Disposition stays pending until the obstacle is gone.
	if count, err := a.CleanupProjectWrites(ctx); err == nil || count != 0 {
		t.Fatalf("cleanup failure was not retained: %d %v", count, err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if count, err := a.CleanupProjectWrites(ctx); err != nil || count != 0 {
		t.Fatalf("retried before backoff elapsed: %d %v", count, err)
	}
	now = now.Add(time.Minute)
	reopened := New(db)
	reopened.now = a.now
	if count, err := reopened.CleanupProjectWrites(ctx); err != nil || count != 1 {
		t.Fatalf("cleanup after reopen: %d %v", count, err)
	}
	assertProjectFileAbsent(t, directory, op.Temp)
	assertProjectFileAbsent(t, directory, op.Backup)
	if got := readProjectFile(t, directory, other.Temp); got != "pending" {
		t.Fatalf("prepared intent's staging bytes changed: %q", got)
	}
	record, ok, err := journal.Operation(ctx, rootID, op.ID)
	if err != nil || !ok || !record.Complete || !record.CleanupComplete {
		t.Fatalf("completion receipt lost: %+v %v %v", record, ok, err)
	}
	if got, err := project.Save(ctx, op.ID, "config.json", initial.Revision, []byte("after")); err != nil || got.Revision != written.Revision {
		t.Fatalf("cannot replay cleaned receipt: %+v %v", got, err)
	}
	if got := readProjectFile(t, directory, "config.json"); got != "after" {
		t.Fatalf("cleanup changed current project bytes: %q", got)
	}
}
