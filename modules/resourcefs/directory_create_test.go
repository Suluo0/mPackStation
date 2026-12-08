package resourcefs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectoryPublicationNeverReplacesEmptyTarget(t *testing.T) {
	dir := t.TempDir()
	proof := strings.Repeat("7a", 16)
	marker, err := directoryReceiptName(proof)
	if err != nil {
		t.Fatal(err)
	}
	stage := marker + "-stage"
	parent, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	pinned, err := parent.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	defer pinned.Close()
	if err := prepareDirectoryStage(parent, stage, marker, proof); err != nil {
		t.Fatal(err)
	}
	if err := parent.Mkdir("target", 0755); err != nil {
		t.Fatal(err)
	}
	foreign, err := parent.Stat("target")
	if err != nil {
		t.Fatal(err)
	}
	if err := renameDirectoryNoReplace(pinned, stage, "target"); err == nil {
		t.Fatal("atomic rename replaced a foreign empty directory")
	}
	got, err := parent.Stat("target")
	if err != nil || !os.SameFile(foreign, got) {
		t.Fatalf("target was changed: %v", err)
	}
	if err := verifyDirectoryReceipt(parent, stage, marker, proof); err != nil {
		t.Fatal(err)
	}

	root, err := OpenRoot(dir, Options{Writable: true})
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := root.CreateDirectoryWithReceipt(t.Context(), "target", proof); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign target returned %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "target")); err != nil {
		t.Fatal(err)
	}
	if _, err := root.CreateDirectoryWithReceipt(t.Context(), "target", proof); err != nil {
		t.Fatal(err)
	}
	if err := verifyDirectoryReceipt(parent, "target", marker, proof); err != nil {
		t.Fatal(err)
	}
}
