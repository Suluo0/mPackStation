package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLauncherArtifactStageIsTheVerifiedPayload(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "registered.mrpack")
	if err := os.WriteFile(source, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	api := &API{dataDir: dir}
	const sha = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	staged, err := api.stageLauncherArtifact(source, sha, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(staged)
	if err != nil || string(bytes) != "abc" {
		t.Fatalf("kernel would read changed source: %q, %v", bytes, err)
	}
	if _, err := api.stageLauncherArtifact(source, sha, 3); err == nil {
		t.Fatal("staged a changed source")
	}
	entries, err := filepath.Glob(filepath.Join(dir, ".launcher-artifact-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("failed verification leaked a staged file: %v, %v", entries, err)
	}
}
