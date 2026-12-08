package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"mpackstation/internal/provider"
	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

// A sparse archive represents a large irrelevant prefix without allocating it.
// Sequential reads are forbidden, so this also proves the public entry point
// chooses random access instead of copying the entire verified archive.
type sparseContentArchive struct {
	prefix int64
	tail   []byte
	read   int64
}

func (r *sparseContentArchive) Size() int64 { return r.prefix + int64(len(r.tail)) }
func (r *sparseContentArchive) Read([]byte) (int, error) {
	panic("archive must not be copied through sequential reads")
}
func (r *sparseContentArchive) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= r.Size() {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.Size()-off {
		n = int(r.Size() - off)
	}
	clear(p[:n])
	start := off
	if start < r.prefix {
		start = r.prefix
	}
	if start < off+int64(n) {
		copy(p[start-off:n], r.tail[start-r.prefix:])
	}
	r.read += int64(n)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func TestExtractModContentLargeArchiveUsesRandomAccess(t *testing.T) {
	var tail bytes.Buffer
	z := zip.NewWriter(&tail)
	const prefix = 123 * 1024 * 1024
	z.SetOffset(prefix)
	addZipFile(t, z, "fabric.mod.json", `{"id":"large_mod","version":"1.0"}`)
	addZipFile(t, z, "data/large_mod/recipe/dirt.json", `{"type":"minecraft:crafting_shapeless","ingredients":[{"item":"minecraft:dirt"}],"result":{"id":"minecraft:stone"}}`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	r := &sparseContentArchive{prefix: prefix, tail: tail.Bytes()}
	out, err := ExtractModContent(r)
	if err != nil || out.ModID != "large_mod" || len(out.Recipes) != 1 {
		t.Fatalf("large valid archive: out=%+v err=%v", out, err)
	}
	if r.read > 1024*1024 {
		t.Fatalf("read %d bytes for a small supported subset", r.read)
	}
	oversize := &sparseContentArchive{prefix: modContentMaxJarBytes + 1}
	if _, err := ExtractModContent(oversize); !errors.Is(err, ErrJarTooLarge) || oversize.read != 0 {
		t.Fatalf("oversize must fail before reading: %v, bytes=%d", err, oversize.read)
	}
}

func addDeclaredEntry(t *testing.T, z *zip.Writer, name string, size uint64) {
	t.Helper()
	if _, err := z.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store, UncompressedSize64: size}); err != nil {
		t.Fatal(err)
	}
}

func TestExtractModContentBudgetRejectsTruncatedSuccess(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	addZipFile(t, z, "fabric.mod.json", `{"id":"budget_mod","version":"1.0"}`)
	for i := 0; i < 11; i++ {
		addDeclaredEntry(t, z, fmt.Sprintf("data/budget_mod/recipe/%d.json", i), modContentMaxEntryBytes)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := ExtractModContent(bytes.NewReader(buf.Bytes()))
	if !errors.Is(err, ErrJarContentTooLarge) || out != nil {
		t.Fatalf("must reject full parse before partial publication: out=%v err=%v", out, err)
	}
}

func TestExtractModContentBudgetIgnoresUnopenedClasses(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	addDeclaredEntry(t, z, "bundled/library.class", modContentMaxTotalBytes+1)
	addZipFile(t, z, "fabric.mod.json", `{"id":"budget_mod","version":"1.0"}`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := ExtractModContent(bytes.NewReader(buf.Bytes()))
	if err != nil || out.ModID != "budget_mod" || out.Stats.ErrorCount != 0 {
		t.Fatalf("unread class must not consume content budget: out=%v err=%v", out, err)
	}
}

func TestExtractModContentArchiveHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := &sparseContentArchive{prefix: 123 * 1024 * 1024}
	if _, err := extractModContentArchive(ctx, r, r.Size()); !errors.Is(err, context.Canceled) || r.read != 0 {
		t.Fatalf("canceled parse read %d bytes: %v", r.read, err)
	}
}

func TestParseModContentBudgetFailureDoesNotPublishPartialContent(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	addZipFile(t, z, "fabric.mod.json", `{"id":"testmod","version":"1.0.0"}`)
	for i := 0; i < 11; i++ {
		addDeclaredEntry(t, z, fmt.Sprintf("data/testmod/recipe/%d.json", i), modContentMaxEntryBytes)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	a, packID, modID := modContentFixture(t)
	ctx := context.Background()
	mod, err := a.repo.GetPackModInPack(ctx, packID, modID)
	if err != nil {
		t.Fatal(err)
	}
	mod.SHA1, _, _ = measuredArchive(buf.Bytes())
	if err := a.repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: mod.SHA1, FilePath: "test:budget", SizeBytes: int64(buf.Len()), ModIDs: []string{"testmod"}, Loaders: []string{"fabric"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.repo.UpdatePackMod(ctx, mod); err != nil {
		t.Fatal(err)
	}
	a.SetProviderRegistry(provider.NewRegistry(&fakeProvider{jar: buf.Bytes()}))
	out, err := a.ParseModContentSync(ctx, packID, modID)
	var taskErr *task.TaskError
	if out != nil || !errors.As(err, &taskErr) || taskErr.Code != "extract_failed" {
		t.Fatalf("must fail instead of publishing partial content: out=%v err=%v", out, err)
	}
	items, _, total, run, err := a.ListModContent(ctx, packID, modID, "", 100, "")
	if err != nil || total != 0 || len(items) != 0 || run.Status != "failed" {
		t.Fatalf("partial content persisted: total=%d run=%v err=%v", total, run, err)
	}
	if run.ErrorMessage != taskErr.Message {
		t.Fatalf("parse status lost actionable error: %q != %q", run.ErrorMessage, taskErr.Message)
	}
}
