package service

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildTracksRegisteredNativeResourceBytesAndPaths(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := t.Context()
	seedPack(t, f.db, f.packID, false)
	if err := f.app.RegisterExportDirectory(ctx, "fixture", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	original := f.save(t, "native-build-save", "", projectTestRecipe)
	unregistered := filepath.Join(f.directory, "data", "demo", "recipes", "unregistered.json")
	if err := os.WriteFile(unregistered, []byte(projectTestRecipe), 0o600); err != nil {
		t.Fatal(err)
	}
	version, err := f.app.CreatePackVersion(ctx, f.packID, "2.1.0", "draft", "", "manual")
	if err != nil {
		t.Fatal(err)
	}
	in := BuildInput{PackID: f.packID, PackVersionID: version.ID, ExportDirName: "fixture"}
	result, err := f.app.BuildPack(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(result.Artifact.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	target := func(name string) string { return "overrides/data/demo/recipes/" + name + ".json" }
	read := func(name string) []byte {
		t.Helper()
		for _, entry := range archive.File {
			if entry.Name != target(name) {
				continue
			}
			file, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			body, err := io.ReadAll(file)
			if err != nil {
				t.Fatal(err)
			}
			return body
		}
		return nil
	}
	if string(read("test")) != projectTestRecipe || read("unregistered") != nil {
		t.Fatal("artifact bytes did not match the registered authority")
	}
	onDisk := filepath.Join(f.directory, filepath.FromSlash(original.Path))
	if err := os.WriteFile(onDisk, []byte(projectTestRecipe+" "), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = f.app.BuildPack(ctx, in)
	wantDomainError(t, err, 422, "build_native_resource_unavailable")
	if err := os.WriteFile(onDisk, []byte(projectTestRecipe), 0o600); err != nil {
		t.Fatal(err)
	}

	moved, err := f.files.Rename(ctx, "native-build-move", original.Path, "data/demo/recipes/moved.json", original.Revision)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := f.app.prepareDelivery(ctx, in)
	if err != nil || plan.assemblyErr != nil || plan.fingerprint == result.SourceFingerprint {
		t.Fatalf("move did not invalidate artifact input: %v, %v", err, plan.assemblyErr)
	}
	found := false
	for _, entry := range plan.input.Files {
		if entry.Path == target("test") {
			t.Fatal("old path stayed in the artifact")
		}
		if entry.Path == target("moved") {
			found = true
		}
	}
	if !found {
		t.Fatal("new registered path missing from the artifact")
	}
	if _, err := f.files.Delete(ctx, "native-build-delete", moved.Path, moved.Revision); err != nil {
		t.Fatal(err)
	}
	final, err := f.app.prepareDelivery(ctx, in)
	if err != nil || final.assemblyErr != nil || final.fingerprint == plan.fingerprint {
		t.Fatalf("delete did not invalidate artifact input: %v, %v", err, final.assemblyErr)
	}
	for _, entry := range final.input.Files {
		if entry.Path == target("moved") {
			t.Fatal("deleted resource stayed in artifact")
		}
	}
}
