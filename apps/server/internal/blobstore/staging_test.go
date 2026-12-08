package blobstore

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // fixture digest
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testStager(t *testing.T, limits BudgetLimits) (*Stager, *Operation) {
	t.Helper()
	s, err := NewStager(t.TempDir(), limits)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.Begin(context.Background(), "fixture-operation")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := o.Close(); err != nil {
			t.Errorf("close operation: %v", err)
		}
	})
	return s, o
}

func TestStageSealReaderAtCommitAndBudgetRelease(t *testing.T) {
	limits := BudgetLimits{ScratchBytes: 1024, BufferBytes: 128, StageSlots: 1, ReaderSlots: 1, FileHandles: 4, Operations: 1, BufferPerStage: 64}
	s, op := testStager(t, limits)
	body := []byte("verified archive bytes")
	h1, h256, h512 := sha1.Sum(body), sha256.Sum256(body), sha512.Sum512(body)
	stage, err := op.Reserve(context.Background(), StageRequest{MaxBytes: 128})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stage.Write(body); err != nil {
		t.Fatal(err)
	}
	receipt, err := stage.Seal(context.Background(), ExpectedDigests{SHA1: hex.EncodeToString(h1[:]), SHA256: hex.EncodeToString(h256[:]), SHA512: hex.EncodeToString(h512[:]), Size: int64(len(body))})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := stage.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := reader.Receipt(); got != receipt {
		t.Fatalf("reader receipt=%+v want %+v", got, receipt)
	}
	window := make([]byte, 8)
	if _, err := reader.ReadAt(window, 3); err != nil && !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if string(window) != string(body[3:11]) {
		t.Fatalf("ReadAt = %q", window)
	}
	targetDir := t.TempDir()
	fileRoot, err := op.OpenFileRoot(context.Background(), targetDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fileRoot.Close(); err != nil {
			t.Errorf("close file root: %v", err)
		}
	})
	target, err := fileRoot.Target("archive.jar")
	if err != nil {
		t.Fatal(err)
	}
	committed := make(chan error, 1)
	go func() { committed <- stage.CommitFile(context.Background(), target) }()
	select {
	case err := <-committed:
		t.Fatalf("commit did not wait for reader close: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	if snap := s.Snapshot(); snap.StageSlots != 1 || snap.ScratchBytes == 0 || snap.ReaderSlots != 1 {
		t.Fatalf("budget released while reader open: %+v", snap)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(targetDir, "archive.jar"))
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("committed body=%q err=%v", got, err)
	}
	if snap := s.Snapshot(); snap != (BudgetSnapshot{FileHandles: 1, Operations: 1}) {
		t.Fatalf("budget after commit: %+v", snap)
	}
	if err := stage.Discard(); err != nil {
		t.Fatal(err)
	}
}

func TestStageCrossChecksProviderReceiptAndNeverOverwrites(t *testing.T) {
	s, op := testStager(t, BudgetLimits{ScratchBytes: 1024, BufferBytes: 64, StageSlots: 1, ReaderSlots: 1, FileHandles: 4, Operations: 1, BufferPerStage: 64})
	stage, err := op.Reserve(context.Background(), StageRequest{MaxBytes: 128})
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("actual")
	_, _ = stage.Write(body)
	if _, err := stage.Seal(context.Background(), ExpectedDigests{SHA1: "not-the-provider-hash", Size: int64(len(body))}); err == nil {
		t.Fatal("expected receipt mismatch")
	}
	if err := stage.Discard(); err != nil {
		t.Fatal(err)
	}
	if snap := s.Snapshot(); snap.StageSlots != 0 || snap.ScratchBytes != 0 || snap.BufferBytes != 0 {
		t.Fatalf("discard leaked quota: %+v", snap)
	}

	stage, err = op.Reserve(context.Background(), StageRequest{MaxBytes: 128})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = stage.Write(body)
	if _, err := stage.Seal(context.Background(), ExpectedDigests{Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	targetDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(targetDir, "same.jar"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	fileRoot, err := op.OpenFileRoot(context.Background(), targetDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fileRoot.Close(); err != nil {
			t.Errorf("close file root: %v", err)
		}
	})
	target, _ := fileRoot.Target("same.jar")
	if err := stage.CommitFile(context.Background(), target); err != nil {
		t.Fatalf("identical destination: %v", err)
	}

	stage, err = op.Reserve(context.Background(), StageRequest{MaxBytes: 128})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = stage.Write([]byte("other"))
	if _, err := stage.Seal(context.Background(), ExpectedDigests{Size: 5}); err != nil {
		t.Fatal(err)
	}
	if err := stage.CommitFile(context.Background(), target); !errors.Is(err, ErrExistingFile) {
		t.Fatalf("different existing file error=%v", err)
	}
	if err := stage.Discard(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(targetDir, "same.jar"))
	if !bytes.Equal(got, body) {
		t.Fatalf("existing destination replaced: %q", got)
	}
}

func TestStageReserveHonorsContextAndSeparateBudgetDimensions(t *testing.T) {
	s, op := testStager(t, BudgetLimits{ScratchBytes: 200, BufferBytes: 64, StageSlots: 1, ReaderSlots: 1, FileHandles: 3, Operations: 1, BufferPerStage: 64})
	first, err := op.Reserve(context.Background(), StageRequest{MaxBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot(); got.ScratchBytes != 200 || got.BufferBytes != 64 || got.StageSlots != 1 || got.FileHandles != 3 || got.Operations != 1 {
		t.Fatalf("unexpected reserved dimensions: %+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := op.Reserve(ctx, StageRequest{MaxBytes: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("reserve canceled error=%v", err)
	}
	if err := first.Discard(); err != nil {
		t.Fatal(err)
	}
}

func TestStagerRootAliasesShareTheSameBudgetOwner(t *testing.T) {
	root := t.TempDir()
	limits := BudgetLimits{ScratchBytes: 1024, BufferBytes: 64, StageSlots: 1, ReaderSlots: 1, FileHandles: 2, Operations: 1, BufferPerStage: 64}
	first, err := NewStager(root, limits)
	if err != nil {
		t.Fatal(err)
	}
	alias, err := NewStager(filepath.Join(root, "."), limits)
	if err != nil {
		t.Fatal(err)
	}
	if first != alias {
		t.Fatal("path aliases created separate staging budgets")
	}
}

func TestRecoverOrphanStagesIsExplicitAndPreservesForeignTemps(t *testing.T) {
	root := t.TempDir()
	stager, err := NewStager(root, BudgetLimits{ScratchBytes: 1024, BufferBytes: 64, StageSlots: 1, ReaderSlots: 1, FileHandles: 2, Operations: 1, BufferPerStage: 64})
	if err != nil {
		t.Fatal(err)
	}
	stagePath := filepath.Join(stager.temp, "mpack-stage-v1-orphan")
	foreignPath := filepath.Join(stager.temp, "blobstore-tmp-keep")
	for _, path := range []string{stagePath, foreignPath} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(stagePath); err != nil {
		t.Fatalf("NewStager must not implicitly recover files: %v", err)
	}
	if err := stager.RecoverOrphanStages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stagePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan stage remains: %v", err)
	}
	if _, err := os.Stat(foreignPath); err != nil {
		t.Fatalf("foreign temp was removed: %v", err)
	}
}

func TestStageReserveFailsFastWhenFDBudgetCannotCoverCommitPeak(t *testing.T) {
	limits := BudgetLimits{ScratchBytes: 1024, BufferBytes: 64, StageSlots: 1, ReaderSlots: 1, FileHandles: 3, Operations: 1, BufferPerStage: 64}
	stager, op := testStager(t, limits)
	rootDir := t.TempDir()
	fileRoot, err := op.OpenFileRoot(context.Background(), rootDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fileRoot.Close(); err != nil {
			t.Errorf("close file root: %v", err)
		}
	})
	start := time.Now()
	if _, err := op.Reserve(context.Background(), StageRequest{MaxBytes: 128}); !errors.Is(err, ErrStageBudget) {
		t.Fatalf("reserve error=%v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("reserve waited for an FD set that cannot cover commit peak: %s", elapsed)
	}
	if got := stager.Snapshot(); got.StageSlots != 0 || got.FileHandles != 1 {
		t.Fatalf("failed reserve did not roll back stage lease: %+v", got)
	}
}
