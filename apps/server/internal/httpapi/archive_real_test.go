package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

type realArchiveManifest struct {
	Inputs                                                                         []struct{ ModID, File, SHA1 string }
	MinecraftJar, MinecraftLanguage, MCVersion, Loader, LoaderVersion, InstanceDir string
}

type realArchiveFixture struct {
	manifest realArchiveManifest
	work     string
	db       *sql.DB
	app      *service.API
	pack     service.Pack
}

// Opt-in real-byte checks share the source manifest but each has its own empty
// database. The selected JARs are opened read-only.
func openRealArchiveFixture(t *testing.T, ctx context.Context) realArchiveFixture {
	t.Helper()
	return createRealArchiveFixture(t, ctx, false)
}

func createRealArchiveFixture(t *testing.T, ctx context.Context, writable bool) realArchiveFixture {
	t.Helper()
	manifestFile := os.Getenv("MPACK_REAL_ARCHIVE_INPUTS")
	if manifestFile == "" {
		t.Skip("opt-in real selected-archive manifest")
	}
	var manifest realArchiveManifest
	body, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, &manifest); err != nil || len(manifest.Inputs) != 194 {
		t.Fatal("complete real manifest required", err)
	}
	work := t.TempDir()
	if writable {
		// The browser editor must never point at the manifest's instance.
		manifest.InstanceDir = filepath.Join(work, "instance")
		dir := filepath.Join(manifest.InstanceDir, "mods")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for i, m := range manifest.Inputs {
			dst := filepath.Join(dir, filepath.Base(m.File))
			src, e := os.Open(m.File)
			if e != nil {
				t.Fatal(e)
			}
			f, e := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if e != nil {
				src.Close()
				t.Fatal(e)
			}
			_, e = f.ReadFrom(src)
			src.Close()
			if closeErr := f.Close(); e != nil || closeErr != nil {
				t.Fatal(e, closeErr)
			}
			manifest.Inputs[i].File = dst
		}
	}
	db, err := store.Open(filepath.Join(work, "real.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	app := service.New(db)
	t.Cleanup(app.CloseArchiveIndexes)
	pack, err := app.CreatePack(ctx, service.CreatePackInput{Name: "Real archive fixture", MCVersion: manifest.MCVersion, Loader: manifest.Loader, LoaderVersion: manifest.LoaderVersion}, "real")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewRepository(db)
	if err = repo.SetPackInstanceDir(ctx, pack.ID, manifest.InstanceDir); err != nil {
		t.Fatal(err)
	}
	for _, input := range manifest.Inputs {
		if err = repo.UpsertJarIndex(ctx, store.JarIndexRecord{SHA1: input.SHA1, FilePath: input.File, ModIDs: []string{input.ModID}}); err != nil {
			t.Fatal(err)
		}
		m := store.PackModRecord{ID: input.ModID, PackID: pack.ID, Source: "local", FileName: filepath.Base(input.File), SHA1: input.SHA1, Status: "installed", DisplayName: input.ModID, Origin: "manual"}
		if writable {
			m.ModID = input.ModID
		}
		if err = repo.AddPackMod(ctx, &m); err != nil {
			t.Fatal(err)
		}
	}
	for _, pair := range []struct{ from, to string }{{manifest.MinecraftJar, filepath.Join(work, "cache", "minecraft-assets", manifest.MCVersion+".jar")}, {manifest.MinecraftLanguage, filepath.Join(work, "cache", "minecraft-assets", manifest.MCVersion, "lang", "zh_cn.json")}} {
		b, e := os.ReadFile(pair.from)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.MkdirAll(filepath.Dir(pair.to), 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(pair.to, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	return realArchiveFixture{manifest, work, db, app, pack}
}

func TestRealOriginalArchiveProductionAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fixture := openRealArchiveFixture(t, ctx)
	manifest, work, db, app, pack := fixture.manifest, fixture.work, fixture.db, fixture.app, fixture.pack
	repo := store.NewRepository(db)
	router := newRouter(app, nil, nil, nil, "real-test")
	readHTTP := func(mod, name, revision string) []byte {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/packs/"+pack.ID+"/mods/"+mod+"/archive/file?path="+url.QueryEscape(name)+"&revision="+revision, nil)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	first := manifest.Inputs[0]
	at := time.Now()
	root, err := app.ListArchiveDirectory(ctx, pack.ID, first.ModID, "", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	firstReadMS := float64(time.Since(at).Microseconds()) / 1000
	if root.Revision == "" {
		t.Fatal("missing revision")
	}
	// Confirm raw access before any search request has triggered indexing.
	z, err := zip.OpenReader(first.File)
	if err != nil {
		t.Fatal(err)
	}
	var sampleName string
	var sampleBody []byte
	for _, entry := range z.File {
		if !entry.FileInfo().IsDir() && strings.HasSuffix(entry.Name, ".json") {
			r, e := entry.Open()
			if e != nil {
				t.Fatal(e)
			}
			sampleBody, e = io.ReadAll(r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			sampleName = entry.Name
			break
		}
	}
	z.Close()
	if sampleName == "" {
		t.Fatal("missing actual JSON sample")
	}
	if !bytes.Equal(readHTTP(first.ModID, sampleName, root.Revision), sampleBody) {
		t.Fatal("raw bytes differ before index")
	}
	at = time.Now()
	if _, err = app.IndexArchiveContent(ctx, pack.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	var result service.ArchiveSearch
	for {
		result, err = app.SearchArchiveContent(ctx, pack.ID, "", "", "", 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Failed) > 0 {
			t.Fatal("failed original source", result.Failed)
		}
		if result.Complete {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	indexMS := float64(time.Since(at).Microseconds()) / 1000
	if len(result.Ready) != 195 {
		t.Fatal("lost original archives", len(result.Ready))
	}
	sources := map[string]string{}
	for _, input := range manifest.Inputs {
		sources[input.ModID] = input.File
	}
	members, err := repo.ListPackMembers(ctx, pack.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if m.ModID == "minecraft" {
			sources[m.ID] = manifest.MinecraftJar
		}
	}
	fileCount, byteReads := 0, 0
	for source, file := range sources {
		zr, e := zip.OpenReader(file)
		if e != nil {
			t.Fatal(e)
		}
		counts := map[string]int{}
		for _, entry := range zr.File {
			if !entry.FileInfo().IsDir() {
				counts[entry.Name]++
			}
		}
		want := 0
		for _, count := range counts {
			if count == 1 {
				want++
			}
		}
		found, e := app.SearchArchiveContent(ctx, pack.ID, source, "", "", 100)
		if e != nil || !found.Complete || found.Total != want {
			zr.Close()
			t.Fatalf("archive coverage %s got=%d want=%d err=%v", source, found.Total, want, e)
		}
		// Read one non-JSON original entry per JAR and compare exact bytes.
		for _, entry := range zr.File {
			if entry.FileInfo().IsDir() || counts[entry.Name] != 1 || strings.HasSuffix(entry.Name, ".json") || entry.UncompressedSize64 > 1<<20 {
				continue
			}
			r, e := entry.Open()
			if e != nil {
				t.Fatal(e)
			}
			wantBytes, e := io.ReadAll(r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			got := readHTTP(source, entry.Name, "")
			if !bytes.Equal(got, wantBytes) {
				t.Fatalf("binary/original mismatch %s/%s", source, entry.Name)
			}
			byteReads++
			break
		}
		fileCount += want
		zr.Close()
	}
	if result.Total != fileCount {
		t.Fatalf("total locator mismatch %d/%d", result.Total, fileCount)
	}
	packKey := sha256.Sum256([]byte(pack.ID))
	indexPath := filepath.Join(work, "mounted-index", hex.EncodeToString(packKey[:]), "main.midx")
	before, err := os.Stat(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	app.CloseArchiveIndexes()
	reopened := service.New(db)
	defer reopened.CloseArchiveIndexes()
	at = time.Now()
	if _, err = reopened.ListArchiveDirectory(ctx, pack.ID, first.ModID, "", "", "", 50); err != nil {
		t.Fatal(err)
	}
	warmDirectoryMS := float64(time.Since(at).Microseconds()) / 1000
	at = time.Now()
	if _, err = reopened.IndexArchiveContent(ctx, pack.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	for {
		warm, e := reopened.SearchArchiveContent(ctx, pack.ID, "", "", "", 100)
		if e != nil {
			t.Fatal(e)
		}
		if len(warm.Failed) > 0 {
			t.Fatal(warm.Failed)
		}
		if warm.Complete {
			if warm.Total != fileCount {
				t.Fatal("reopen lost locators", warm.Total)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	warmIndexMS := float64(time.Since(at).Microseconds()) / 1000
	after, err := os.Stat(indexPath)
	if err != nil || after.Size() != before.Size() {
		t.Fatal("reopen duplicated index segments", err)
	}
	var runs int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM mod_content_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatal("unexpected semantic parse", runs, err)
	}
	summary := map[string]any{"pass": true, "archives": 195, "originalFiles": fileCount, "firstDirectoryMS": firstReadMS, "basicIndexMS": indexMS, "reopenDirectoryMS": warmDirectoryMS, "reopenIndexMS": warmIndexMS, "indexBytes": after.Size(), "reopenAppendedBytes": after.Size() - before.Size(), "exactHTTPReads": byteReads + 1, "legacyParseRuns": runs, "sampleJSON": sampleName, "scope": "production service and HTTP handlers; original JARs read-only; all unique ZIP file entries independently counted; OS caches uncontrolled"}
	output, _ := json.MarshalIndent(summary, "", "  ")
	t.Log(string(output))
	if target := os.Getenv("MPACK_REAL_ARCHIVE_OUTPUT"); target != "" {
		if err = os.WriteFile(target, append(output, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if indexMS > 60000 {
		t.Fatal(fmt.Sprintf("basic index exceeded 60s: %.3fms", indexMS))
	}
}
