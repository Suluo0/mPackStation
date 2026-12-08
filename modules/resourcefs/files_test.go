package resourcefs_test

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

func writableRoot(t *testing.T, max int64) (*resourcefs.Root, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := resourcefs.OpenRoot(dir, resourcefs.Options{Writable: true, MaxFileBytes: max})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root, dir
}

func TestPortablePathPolicy(t *testing.T) {
	bad := []string{"", ".", "..", "../outside", "/root", "C:/file", `dir\file`, "a//b", "a/../b", "file:", "file ", "file.", "CON.txt", "COM1", "COM¹.txt", "LPT²", "a\x00b", "a\nb", "x.resourcefs-abc"}
	for _, name := range bad {
		t.Run(name, func(t *testing.T) {
			if !errors.Is(resourcefs.ValidatePath(name), resourcefs.ErrPath) {
				t.Errorf("accepted %q", name)
			}
		})
	}
	for _, name := range []string{"config/server.json", "数据包/配方.json", "COM10.txt", "console.log", "assets/demo/door.png"} {
		if err := resourcefs.ValidatePath(name); err != nil {
			t.Errorf("rejected %q: %v", name, err)
		}
	}
}

func TestRootReadListBoundsAndClose(t *testing.T) {
	ctx := context.Background()
	root, dir := writableRoot(t, 8)
	if err := root.Mkdir(ctx, "config"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config", "one.txt"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, body, err := root.Read(ctx, "config/one.txt", "")
	if err != nil || string(body) != "content" || len(f.Revision) != 64 {
		t.Fatalf("read: %#v %q %v", f, body, err)
	}
	if _, _, err = root.Read(ctx, "config/one.txt", strings.Repeat("0", 64)); !errors.Is(err, resourcefs.ErrConflict) {
		t.Fatal(err)
	}
	entries, err := root.List(ctx, ".")
	if err != nil || len(entries) != 1 || !entries[0].Directory {
		t.Fatalf("list: %#v %v", entries, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "large"), []byte("123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = root.Read(ctx, "large", ""); !errors.Is(err, resourcefs.ErrTooLarge) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err = root.Read(canceled, "large", ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, _, err = root.Read(ctx, "../outside", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatal(err)
	}
	if err = root.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = root.Read(ctx, "large", ""); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatal(err)
	}
}

func TestReadOnlyAndSymlinkConfinement(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	root, err := resourcefs.OpenRoot(dir, resourcefs.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.Mkdir(ctx, "new"); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatal(err)
	}
	if _, err = root.PrepareWrite(ctx, "save", "file", "", []byte("x")); !errors.Is(err, resourcefs.ErrReadOnly) {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err = os.WriteFile(filepath.Join(outside, "secret"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = makeDirectoryLink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, _, err = root.Read(ctx, "linked/secret", ""); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatalf("symlink followed: %v", err)
	}
}

func makeZip(t *testing.T, dir string, names []string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, "mod.jar"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range names {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("entry:" + name)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveSingleEntryAndLifetime(t *testing.T) {
	ctx := context.Background()
	root, dir := writableRoot(t, 0)
	makeZip(t, dir, []string{"data/demo/recipe/a.json", "assets/demo/lang/zh_cn.json"})
	a, err := root.OpenArchive(ctx, "mod.jar", resourcefs.ArchiveLimits{})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if len(a.Revision()) != 64 {
		t.Fatal("missing archive revision")
	}
	body, err := a.ReadEntry(ctx, "data/demo/recipe/a.json")
	if err != nil || !reflect.DeepEqual(body, []byte("entry:data/demo/recipe/a.json")) {
		t.Fatalf("entry: %q %v", body, err)
	}
	if _, err = a.ReadEntry(ctx, "absent"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err = a.ReadEntry(ctx, "../outside"); !errors.Is(err, resourcefs.ErrPath) {
		t.Fatal(err)
	}
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.ReadEntry(ctx, "data/demo/recipe/a.json"); !errors.Is(err, resourcefs.ErrClosed) {
		t.Fatal(err)
	}
}

func TestArchiveRejectsUnsafeDuplicatesAndBudget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		names  []string
		limits resourcefs.ArchiveLimits
		want   error
	}{
		{"escape", []string{"../escape"}, resourcefs.ArchiveLimits{}, resourcefs.ErrPath},
		{"duplicate", []string{"same", "same"}, resourcefs.ArchiveLimits{}, resourcefs.ErrConflict},
		{"entries", []string{"a", "b"}, resourcefs.ArchiveLimits{MaxEntries: 1}, resourcefs.ErrTooLarge},
		{"entry-bytes", []string{"large"}, resourcefs.ArchiveLimits{MaxEntryBytes: 4}, resourcefs.ErrTooLarge},
		{"total-bytes", []string{"a", "b"}, resourcefs.ArchiveLimits{MaxTotalBytes: 10}, resourcefs.ErrTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, dir := writableRoot(t, 0)
			makeZip(t, dir, tc.names)
			a, err := root.OpenArchive(context.Background(), "mod.jar", tc.limits)
			if a != nil {
				_ = a.Close()
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
