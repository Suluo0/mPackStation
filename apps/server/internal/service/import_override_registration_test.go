package service

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRegisterExistingImportOverridesOnlyUsesMatchingInstanceFiles(t *testing.T) {
	ctx := context.Background()
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	dir := t.TempDir()
	if err := app.repo.SetPackInstanceDir(ctx, packID, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"present.toml": "client-original", "modified.toml": "user changes"} {
		if err := os.WriteFile(filepath.Join(dir, "config", name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(t.TempDir(), "historical.mrpack")
	writeZipEntry(t, archive, map[string]string{
		"modrinth.index.json":                  `{"formatVersion":1,"name":"P7","game":"minecraft","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15"},"files":[]}`,
		"overrides/config/present.toml":        "common-original",
		"client-overrides/config/present.toml": "client-original",
		"overrides/config/modified.toml":       "old bytes",
		"server-overrides/config/server.toml":  "server-only",
	})
	hash, _, err := hashFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO import_previews(id,token_hash,input_hash,source,staged_path,expires_at,consumed_at,created_at,consumed_task_id,input_fixed,result_pack_id)
		VALUES('old-preview',? ,?,'local_zip','expired-copy',10,1,1,'original-task',1,?)`, hash, hash, packID)
	service := NewImportService(db)
	result, err := service.RegisterExistingImportOverrides(ctx, packID, archive, "register-test")
	if err != nil || result.Registered != 1 || result.Unmatched != 1 || result.Variants != 3 {
		t.Fatalf("registration = %+v, %v", result, err)
	}
	replay, err := service.RegisterExistingImportOverrides(ctx, packID, archive, "register-replay")
	if err != nil || replay.Registered != 0 || replay.Unchanged != 1 || replay.Unmatched != 1 {
		t.Fatalf("re-registration = %+v, %v", replay, err)
	}
	foreign := filepath.Join(t.TempDir(), "another-pack.mrpack")
	writeZipEntry(t, foreign, map[string]string{
		"modrinth.index.json":                  `{"formatVersion":1,"name":"Other pack","game":"minecraft","dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15"},"files":[]}`,
		"client-overrides/config/present.toml": "client-original",
		"server-overrides/config/server.toml":  "replaced by a foreign archive",
		"server-overrides/mods/alien.jar":      "foreign server-only jar",
	})
	rejectedVariants, err := service.RegisterExistingImportOverrides(ctx, packID, foreign, "register-foreign")
	if err != nil || rejectedVariants.UnverifiedVariants != 2 || rejectedVariants.Unchanged != 1 {
		t.Fatalf("foreign archive registration = %+v, %v", rejectedVariants, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "config", "modified.toml")); err != nil || string(data) != "user changes" {
		t.Fatal("repair modified the instance")
	}
	if err := app.RegisterExportDirectory(ctx, "repair", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	built, err := app.BuildPack(ctx, BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "repair"})
	if err != nil {
		t.Fatal(err)
	}
	export, err := zip.OpenReader(built.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer export.Close()
	wanted := map[string]string{
		"overrides/config/present.toml":        "common-original",
		"client-overrides/config/present.toml": "client-original",
		"server-overrides/config/server.toml":  "server-only",
	}
	for _, file := range export.File {
		if file.Name == mrpackManifestPath {
			continue
		}
		body, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(body)
		_ = body.Close()
		if err != nil || wanted[file.Name] != string(data) {
			t.Fatalf("unexpected output %s %q %v", file.Name, data, err)
		}
		delete(wanted, file.Name)
	}
	if len(wanted) != 0 {
		t.Fatalf("repair omitted: %+v", wanted)
	}
}
