package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/store"
)

func TestObserveExternalProjectFilesUsesDigestAndDistinguishesMissing(t *testing.T) {
	ctx := context.Background()
	f := newProjectFileFixture(t)
	changed := f.createFile(t, "watch-changed", "changed.txt", []byte("aaaa"))
	removed := f.createFile(t, "watch-removed", "removed.txt", []byte("gone"))
	unavailable := f.createFile(t, "watch-unavailable", "unavailable.txt", []byte("file"))
	disk := func(name string) string { return filepath.Join(f.dir, filepath.FromSlash(name)) }
	old, err := os.Stat(disk("changed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, "changed.txt", []byte("bbbb"))
	if err := os.Chtimes(disk("changed.txt"), old.ModTime(), old.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(disk("removed.txt"), disk("moved.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(disk("unavailable.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(disk("unavailable.txt"), 0o700); err != nil {
		t.Fatal(err)
	}

	observed, err := f.app.observeExternalProjectFiles(ctx, store.ProjectObservationCursor{})
	if err != nil || observed.Checked != 3 || observed.Changed != 1 || observed.Removed != 1 || observed.Unavailable != 1 {
		t.Fatalf("reconciliation: %+v err=%v", observed, err)
	}
	got, err := f.app.GetProjectFile(ctx, f.packID, deref(t, changed.EntryID))
	if err != nil || deref(t, got.Revision) != sha256Hex([]byte("bbbb")) {
		t.Fatalf("changed: %+v err=%v", got, err)
	}
	_, err = f.app.GetProjectFile(ctx, f.packID, deref(t, removed.EntryID))
	wantDomainError(t, err, 410, "project_file_gone")
	var live int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM project_file_entries WHERE entry_id=?", deref(t, unavailable.EntryID)).Scan(&live); err != nil || live != 1 {
		t.Fatalf("directory replacement live=%d err=%v", live, err)
	}
	body, err := os.ReadFile(disk("moved.txt"))
	if err != nil || string(body) != "gone" {
		t.Fatalf("external rename destination: %q err=%v", body, err)
	}
}

