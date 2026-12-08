package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mpackstation/internal/store"
)

const importArchiveMaxBytes = 2 << 30

func importStageDirectory(dataDir string) string {
	if dataDir == "" {
		return os.TempDir()
	}
	return filepath.Join(dataDir, "tmp")
}

// freezeImportInput takes a private copy before inspecting an archive. Confirm
// and the worker verify its content identity, independent of the original path.
func freezeImportInput(stageDir string, source io.Reader) (string, string, error) {
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return "", "", err
	}
	staged, err := os.CreateTemp(stageDir, "mpack-import-*")
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(staged, h), io.LimitReader(source, importArchiveMaxBytes+1))
	if err == nil && n > importArchiveMaxBytes {
		err = ErrImportUnsafeArchive
	}
	if err == nil {
		err = staged.Sync()
	}
	err = errors.Join(err, staged.Close())
	if err != nil {
		_ = os.Remove(staged.Name())
		return "", "", err
	}
	return staged.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

func openVerifiedImportInput(p store.ImportPreviewRecord) (*os.File, int64, string, error) {
	if p.StagedPath == "" {
		return nil, 0, "", ErrImportUnsafeArchive
	}
	file, err := os.Open(p.StagedPath)
	if err != nil {
		return nil, 0, "", ErrImportUnsafeArchive
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > importArchiveMaxBytes {
		_ = file.Close()
		return nil, 0, "", ErrImportUnsafeArchive
	}
	h := sha256.New()
	size, err := io.Copy(h, io.LimitReader(file, importArchiveMaxBytes+1))
	if err != nil || size != info.Size() {
		_ = file.Close()
		return nil, 0, "", ErrImportUnsafeArchive
	}
	digest := h.Sum(nil)
	if !strings.EqualFold(p.InputHash, hex.EncodeToString(digest)) {
		_ = file.Close()
		return nil, 0, "", &DomainError{Status: 422, Code: "import_input_mismatch", Message: "导入输入与预览时不一致，请重新预览"}
	}
	return file, size, digestFields([]byte(p.ID), digest), nil
}
