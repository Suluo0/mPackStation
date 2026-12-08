package service

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strings"
)

const maxLauncherArtifactSize = 8 << 30

// stageLauncherArtifact supplies the kernel with the exact bytes verified here.
// The registered artifact path can otherwise be replaced before the kernel opens it.
func (a *API) stageLauncherArtifact(path, expectedHash string, expectedSize int64) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != expectedSize || expectedSize <= 0 || expectedSize > maxLauncherArtifactSize {
		return "", ErrArtifactMissing
	}
	source, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer source.Close()
	opened, err := source.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", ErrArtifactMissing
	}
	stage, err := os.CreateTemp(a.dataDir, ".launcher-artifact-*.mrpack")
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = stage.Close()
			_ = os.Remove(stage.Name())
		}
	}()
	hash := sha256.New()
	copied, err := io.Copy(io.MultiWriter(stage, hash), io.LimitReader(source, expectedSize+1))
	if err != nil {
		return "", err
	}
	if copied != expectedSize || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expectedHash) {
		return "", ErrArtifactMissing
	}
	if err := stage.Close(); err != nil {
		return "", err
	}
	keep = true
	return stage.Name(), nil
}
