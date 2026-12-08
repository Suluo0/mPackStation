package resourcefs_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

// A directory is created without a journal intent: an empty directory carries no
// bytes to recover and no content revision to expect, so a persisted intent could
// only ever claim work the module has already finished. These tests pin that the
// host journal stays untouched.

func TestCreateDirectoryMakesOneRealDirectory(t *testing.T) {
	j := newJournal()
	p, _, dir := project(t, j)
	ctx := context.Background()

	if _, err := p.CreateDirectory(ctx, "assets"); err != nil {
		t.Fatal(err)
	}
	entry, err := p.CreateDirectory(ctx, "assets/new")
	if err != nil {
		t.Fatal(err)
	}
	if !entry.Directory || entry.Name != "new" || entry.Path != "assets/new" {
		t.Fatalf("entry = %+v", entry)
	}
	info, err := os.Stat(filepath.Join(dir, "assets", "new"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", info.Name())
	}
	entries, err := p.List(ctx, "assets")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != "assets/new" {
		t.Fatalf("List = %+v", entries)
	}
	// A directory the caller just created is a real parent: Save into it must work
	// without the file writer ever creating a path of its own.
	if _, err := p.Save(ctx, "op-1", "assets/new/a.json", "", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	// Only the save was journaled. Creating a directory persisted no intent, so
	// there is nothing for a later recovery pass to replay for it.
	if j.prepared != 1 || len(j.operations) != 1 {
		t.Fatalf("journal after create+save = %+v (prepared %d)", j.operations, j.prepared)
	}
}

func TestCreateDirectoryRootLevelAndNestedParents(t *testing.T) {
	j := newJournal()
	p, _, dir := project(t, j)
	ctx := context.Background()
	if _, err := p.CreateDirectory(ctx, "top"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "top")); err != nil {
		t.Fatal(err)
	}
	// One call still creates exactly one level: a path with a missing intermediate
	// is refused rather than silently made recursive.
	if _, err := p.CreateDirectory(ctx, "top/deeper/deeperstill"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("two-level gap err = %v, want ErrPath", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "top", "deeper")); !os.IsNotExist(err) {
		t.Fatalf("the refused create still left an intermediate: %v", err)
	}
	if _, err := p.CreateDirectory(ctx, "top/deeper"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateDirectory(ctx, "top/deeper/deeperstill"); err != nil {
		t.Fatal(err)
	}
	if j.prepared != 0 || len(j.operations) != 0 {
		t.Fatalf("a directory creation reached the journal: %+v", j.operations)
	}
}

func TestCreateDirectoryRefusesExistingEntries(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	seed(t, dir, "file.json", []byte(`{"a":1}`))
	before, err := os.ReadFile(filepath.Join(dir, "file.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateDirectory(ctx, "file.json"); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("over a file err = %v, want ErrConflict", err)
	}
	if _, err := p.CreateDirectory(ctx, "file.json/child"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("under a file err = %v, want ErrPath", err)
	}
	if _, err := p.CreateDirectory(ctx, "dup"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateDirectory(ctx, "dup"); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("over a directory err = %v, want ErrConflict", err)
	}
	// Refusing is not half-doing: the existing file keeps its bytes and the existing
	// directory keeps holding nothing.
	after, err := os.ReadFile(filepath.Join(dir, "file.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("the refused create rewrote %q", after)
	}
	entries, err := p.List(ctx, "dup")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the repeated create filled the directory: %+v", entries)
	}
}

func TestCreateDirectoryRefusesUnusableNames(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	for _, name := range []string{"", ".", "..", "../outside", "/root", "a//b", "a/../b", `a\b`, "CON", "file ", "file.", "x.resourcefs-abc", ".resourcefs-abc.deleted", "ok/.resourcefs-abc.deleted"} {
		if _, err := p.CreateDirectory(ctx, name); !errors.Is(err, resourcefs.ErrPath) {
			t.Fatalf("name %q err = %v, want ErrPath", name, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a refused name still reached the disk: %+v", entries)
	}
}

func TestCreateDirectoryRespectsWritePermission(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	ro, err := resourcefs.OpenRoot(dir, resourcefs.Options{MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := ro.CreateDirectory(ctx, "nope"); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("read-only err = %v, want ErrReadOnly", err)
	}

	guarded, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024, WriteAllowed: func(name string) bool {
		return !strings.HasPrefix(name, "locked/") && name != "locked"
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer guarded.Close()
	if _, err := guarded.CreateDirectory(ctx, "open"); err != nil {
		t.Fatal(err)
	}
	// The policy is consulted before the parent's absence: "you may not create here"
	// is the caller's fact, while a missing parent would describe a path the caller
	// could retry by creating, which is not the refusal meant here.
	if _, err := guarded.CreateDirectory(ctx, "locked/inside"); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatalf("excluded err = %v, want ErrReadOnly", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "locked")); !os.IsNotExist(err) {
		t.Fatalf("the excluded create still made the parent: %v", err)
	}
}

func TestCreateDirectoryAfterClose(t *testing.T) {
	root, _ := writableRoot(t, 1024)
	if _, err := root.CreateDirectory(context.Background(), "before"); err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := root.CreateDirectory(context.Background(), "after"); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("closed root err = %v, want ErrClosed", err)
	}
	p, err := resourcefs.NewProject("example", root, newJournal())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.CreateDirectory(context.Background(), "also"); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("project over a closed root err = %v, want ErrClosed", err)
	}
}

func TestCreateDirectoryRefusesASymlinkedParent(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	// makeDirectoryLink is the package's own helper: on Windows it falls back to a
	// junction when the process lacks the symlink privilege, so this refusal is
	// actually exercised rather than skipped.
	if err := makeDirectoryLink(filepath.Join(outside, "real"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.CreateDirectory(context.Background(), "link/child"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("symlinked parent err = %v, want ErrPath", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "real", "child")); !os.IsNotExist(err) {
		t.Fatalf("the write escaped through the link: %v", err)
	}
	// The link is a directory to any other program, so listing it must be refused too:
	// an addressable-but-escaping window is not a project directory.
	if _, err := root.ListDirectory(context.Background(), "link", "", 10); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("listing through a link err = %v, want ErrPath", err)
	}
}

// TestMkdirAndCreateDirectoryShareOneRule keeps the older single-error API as a
// wrapper rather than a second, unchecked way to make a directory.
func TestMkdirAndCreateDirectoryShareOneRule(t *testing.T) {
	root, dir := writableRoot(t, 1024)
	ctx := context.Background()
	if err := root.Mkdir(ctx, "same"); err != nil {
		t.Fatal(err)
	}
	if _, err := root.CreateDirectory(ctx, "same"); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("create over Mkdir's directory err = %v, want ErrConflict", err)
	}
	if err := root.Mkdir(ctx, "same"); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatalf("Mkdir over an existing directory err = %v, want ErrConflict", err)
	}
	if err := root.Mkdir(ctx, "missing/child"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("Mkdir into a missing parent err = %v, want ErrPath", err)
	}
	if _, err := root.CreateDirectory(ctx, "missing/child"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("CreateDirectory into a missing parent err = %v, want ErrPath", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Fatalf("a refused Mkdir created a parent: %v", err)
	}
	// Both report the same directory: the entry a caller can list.
	entry, err := root.CreateDirectory(ctx, "listed")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Name != "listed" || !entry.Directory {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestListDirectoryPagesWithoutGapsOrRepeats(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	for _, name := range []string{"m.json", "a.json", "z.json", "c.json"} {
		seed(t, dir, name, []byte("{}"))
	}
	if _, err := p.CreateDirectory(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	full, err := p.List(ctx, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(full) != 5 {
		t.Fatalf("seeded listing = %+v", full)
	}
	var paged []resourcefs.Entry
	cursor := ""
	for page := 0; ; page++ {
		if page > 10 {
			t.Fatal("paging never ended")
		}
		out, err := p.ListDirectory(ctx, ".", cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Entries) > 2 {
			t.Fatalf("a page of limit 2 held %+v", out.Entries)
		}
		if len(out.Entries) == 0 && out.NextCursor != "" {
			t.Fatalf("an empty page still asked to continue: %+v", out)
		}
		if out.Parent != "." {
			t.Fatalf("parent = %q", out.Parent)
		}
		paged = append(paged, out.Entries...)
		if out.NextCursor == "" {
			break
		}
		cursor = out.NextCursor
	}
	if !slices.EqualFunc(paged, full, func(a, b resourcefs.Entry) bool { return a.Path == b.Path }) {
		t.Fatalf("paged = %+v\nfull   = %+v", paged, full)
	}
	// A page limit above the remaining entries says so by returning no cursor.
	last, err := p.ListDirectory(ctx, ".", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(last.Entries) != 5 || last.NextCursor != "" {
		t.Fatalf("whole level in one page = %+v cursor %q", last.Entries, last.NextCursor)
	}
	// A cursor at the final name is exhausted rather than looping.
	tail, err := p.ListDirectory(ctx, ".", "z.json", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(tail.Entries) != 0 || tail.NextCursor != "" {
		t.Fatalf("exhausted page = %+v cursor %q", tail.Entries, tail.NextCursor)
	}
	// A page over an empty directory is complete rather than absent.
	empty, err := p.ListDirectory(ctx, "b", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Entries) != 0 || empty.NextCursor != "" {
		t.Fatalf("empty directory page = %+v", empty)
	}
}

func TestListDirectorySkipsStagedNames(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	seed(t, dir, "keep.json", []byte("{}"))
	seed(t, dir, ".resourcefs-abc123.deleted", []byte("recovering"))
	seed(t, dir, "sub/.resourcefs-def456.deleted", []byte("recovering"))
	out, err := p.ListDirectory(ctx, ".", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 || out.Entries[0].Name != "keep.json" || out.Entries[1].Name != "sub" {
		t.Fatalf("page = %+v", out.Entries)
	}
	// A staged name as a cursor is not a window into the recovery surface.
	if _, err := p.ListDirectory(ctx, ".", ".resourcefs-abc123.deleted", 50); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("staged cursor err = %v, want ErrPath", err)
	}
	if _, err := p.CreateDirectory(ctx, "sub/.resourcefs-ghi789.deleted"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("staged create err = %v, want ErrPath", err)
	}
}

func TestListDirectoryTotalCountsTheWholeLevelInOnePass(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	for _, name := range []string{"m.json", "a.json", "z.json", "c.json"} {
		seed(t, dir, name, []byte("{}"))
	}
	if _, err := p.CreateDirectory(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	full, err := p.List(ctx, ".")
	if err != nil {
		t.Fatal(err)
	}
	// The count is the size of the level, not the size of the window: a page of two out
	// of five still reports five.
	first, err := p.ListDirectory(ctx, ".", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if first.Total != len(full) || first.Total != 5 {
		t.Fatalf("Total = %d, want the whole level of %d entries", first.Total, len(full))
	}
	if len(first.Entries) != 2 {
		t.Fatalf("window = %+v", first.Entries)
	}
	// Every page of the same level reports the same number, including the exhausted one,
	// because it counts the level rather than what is left to hand out.
	second, err := p.ListDirectory(ctx, ".", first.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := p.ListDirectory(ctx, ".", "z.json", 2)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := p.ListDirectory(ctx, ".", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for name, page := range map[string]resourcefs.DirectoryPage{"second": second, "tail": tail, "whole": whole} {
		if page.Total != 5 {
			t.Fatalf("%s page Total = %d, want 5", name, page.Total)
		}
	}
	if len(whole.Entries) != whole.Total {
		t.Fatalf("an unbounded page = %d entries with Total %d", len(whole.Entries), whole.Total)
	}
	// Names the project cannot address are outside both the window and the count.
	seed(t, dir, ".resourcefs-abc123.deleted", []byte("recovering"))
	hidden, err := p.ListDirectory(ctx, ".", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Total != 5 || len(hidden.Entries) != 5 {
		t.Fatalf("staged name counted: Total %d entries %d", hidden.Total, len(hidden.Entries))
	}
	// An empty level counts zero, which is a number and not an absent one.
	empty, err := p.ListDirectory(ctx, "b", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Total != 0 || len(empty.Entries) != 0 {
		t.Fatalf("empty level = %+v", empty)
	}
}

func TestListDirectoryRejectsBadLimitsAndCursors(t *testing.T) {
	p, _, _ := project(t, newJournal())
	ctx := context.Background()
	// Zero means "the default page", which is a valid request. The bounds are the
	// same refusal the package already uses for an out-of-range query page.
	if _, err := p.ListDirectory(ctx, ".", "", 0); err != nil {
		t.Fatalf("default page err = %v", err)
	}
	if _, err := p.ListDirectory(ctx, ".", "", 1); err != nil {
		t.Fatalf("smallest page err = %v", err)
	}
	if _, err := p.ListDirectory(ctx, ".", "", 500); err != nil {
		t.Fatalf("largest page err = %v", err)
	}
	for _, limit := range []int{-1, 501, 1_000} {
		if _, err := p.ListDirectory(ctx, ".", "", limit); !errors.Is(err, resourcefs.ErrPath) {
			t.Fatalf("limit %d err = %v, want ErrPath", limit, err)
		}
	}
	for _, cursor := range []string{"../x", "a/b", `a\b`, ".resourcefs-x", "keep.json ", ".", ".."} {
		if _, err := p.ListDirectory(ctx, ".", cursor, 10); !errors.Is(err, resourcefs.ErrPath) {
			t.Fatalf("cursor %q err = %v, want ErrPath", cursor, err)
		}
	}
	if _, err := p.ListDirectory(ctx, "../outside", "", 10); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("escaping parent err = %v, want ErrPath", err)
	}
}

// TestListDirectoryRequiresARealParent keeps "not a directory" a path refusal
// instead of the platform's own errno text: the same request must be answered the
// same way on every OS, and a host cannot show a user "the directory name is
// invalid" from one machine and "not a directory" from another.
func TestListDirectoryRequiresARealParent(t *testing.T) {
	p, _, dir := project(t, newJournal())
	ctx := context.Background()
	seed(t, dir, "keep.json", []byte("{}"))
	if _, err := p.ListDirectory(ctx, "keep.json", "", 10); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("parent that is a file err = %v, want ErrPath", err)
	}
	if _, err := p.ListDirectory(ctx, "no/such/place", "", 10); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("missing parent err = %v, want ErrPath", err)
	}
	if _, err := p.CreateDirectory(ctx, "empty"); err != nil {
		t.Fatal(err)
	}
	page, err := p.ListDirectory(ctx, "empty", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Parent != "empty" || len(page.Entries) != 0 || page.NextCursor != "" {
		t.Fatalf("created directory page = %+v", page)
	}
}

func TestListDirectoryAfterClose(t *testing.T) {
	p, _, _ := project(t, newJournal())
	ctx := context.Background()
	if _, err := p.ListDirectory(ctx, ".", "", 10); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ListDirectory(ctx, ".", "", 10); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatalf("closed project err = %v, want ErrClosed", err)
	}
}
