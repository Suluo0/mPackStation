package blobstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const snapshotLimit = 32 << 20
const snapshotStateLimit = 4 << 20

var ErrSnapshotPath = errors.New("invalid snapshot path")
var ErrSnapshotState = errors.New("invalid snapshot synchronization state")

// SnapshotConflictError reports relative export paths changed outside the app.
type SnapshotConflictError struct{ Paths []string }

func (e *SnapshotConflictError) Error() string {
	return "external snapshot changes: " + strings.Join(e.Paths, ", ")
}

type snapshotRecord struct {
	Hash     string `json:"hash,omitempty"`
	Pending  string `json:"pending,omitempty"`
	Deleting bool   `json:"deleting,omitempty"`
}

type snapshotState struct {
	Format int                       `json:"format"`
	Files  map[string]snapshotRecord `json:"files"`
}

// SyncSnapshots exports app snapshots without overwriting external edits.
// The caller serializes operations for the export directory. A private journal
// records both previous and intended hashes before writes, so an interrupted
// batch can resume without mistaking its own completed writes for external edits.
// Missing/obsolete entries are retained; this API never deletes user files.
func SyncSnapshots(ctx context.Context, dir, stateDir, key string, files map[string][]byte) error {
	return syncSnapshots(ctx, dir, stateDir, key, files, "")
}

// SyncManagedSnapshots also removes obsolete content/quest exports previously
// owned by this instance baseline. It backs up exact bytes before removal and
// journals intent before touching files. Unowned files are never pruned.
func SyncManagedSnapshots(ctx context.Context, dir, stateDir, backupDir, key string, files map[string][]byte) error {
	if backupDir == "" {
		return ErrSnapshotPath
	}
	return syncSnapshots(ctx, dir, stateDir, key, files, backupDir)
}

func managedSnapshotPath(path string) bool {
	return snapshotPath(path) && (path == "quests/book.json" || (strings.HasPrefix(path, "content/") && strings.HasSuffix(path, ".json") && len(path) > len("content/.json")))
}

func syncSnapshots(ctx context.Context, dir, stateDir, key string, files map[string][]byte, backupDir string) error {
	if len(key) != 64 || !snapshotDigest(key) {
		return ErrSnapshotPath
	}
	if err := snapshotDirectory(dir, false); err != nil {
		return err
	}
	if err := snapshotDirectory(stateDir, true); err != nil {
		return err
	}
	statePath := filepath.Join(stateDir, key+".json")
	state, err := readSnapshotState(statePath)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	for path, body := range files {
		if !snapshotPath(path) || len(body) > snapshotLimit {
			return ErrSnapshotPath
		}
		paths = append(paths, path)
	}
	if backupDir != "" {
		for path := range state.Files {
			if _, exists := files[path]; !exists && managedSnapshotPath(path) {
				paths = append(paths, path)
			}
		}
	}
	sort.Strings(paths)
	observed := map[string]string{}
	conflicts := []string{}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		hash, err := snapshotFileHash(dir, path)
		if err != nil {
			return err
		}
		observed[path] = hash
		previous := state.Files[path]
		if _, exists := files[path]; !exists {
			if hash != "" && hash != previous.Hash && hash != previous.Pending {
				conflicts = append(conflicts, path)
			}
			continue
		}
		desired := snapshotHash(files[path])
		// Equal bytes are safe to adopt, including a write completed before a crash.
		if hash == desired {
			continue
		}
		if hash == "" {
			if previous.Hash != "" && !(backupDir != "" && previous.Deleting) { // An external deletion must not be resurrected.
				conflicts = append(conflicts, path)
			}
		} else if hash != previous.Hash && hash != previous.Pending {
			conflicts = append(conflicts, path)
		}
	}
	if len(conflicts) > 0 {
		return &SnapshotConflictError{Paths: conflicts}
	}
	// Preserve every obsolete file before any write or delete in this batch.
	for _, path := range paths {
		if _, exists := files[path]; exists || observed[path] == "" {
			continue
		}
		body, exists, err := ReadSnapshot(ctx, dir, path)
		if err != nil {
			return err
		}
		if !exists || snapshotHash(body) != observed[path] {
			return &SnapshotConflictError{Paths: []string{path}}
		}
		if _, err := BackupSnapshot(ctx, backupDir, body); err != nil {
			return err
		}
	}
	for _, path := range paths {
		if _, exists := files[path]; !exists {
			if observed[path] == "" {
				delete(state.Files, path)
			} else {
				state.Files[path] = snapshotRecord{Hash: observed[path], Deleting: true}
			}
			continue
		}
		desired := snapshotHash(files[path])
		if observed[path] == desired {
			state.Files[path] = snapshotRecord{Hash: desired}
		} else {
			state.Files[path] = snapshotRecord{Hash: observed[path], Pending: desired}
		}
	}
	if err := writeSnapshotState(statePath, state); err != nil {
		return err
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := snapshotFileHash(dir, path)
		if err != nil {
			return err
		}
		if _, exists := files[path]; !exists {
			if current == "" {
				continue
			}
			if current != observed[path] {
				return &SnapshotConflictError{Paths: []string{path}}
			}
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(path))); err != nil {
				return err
			}
			continue
		}
		if current == snapshotHash(files[path]) {
			continue
		}
		// Check again immediately before replacement; a changed file stays intact.
		if current != observed[path] {
			return &SnapshotConflictError{Paths: []string{path}}
		}
		parent := filepath.Dir(filepath.Join(dir, filepath.FromSlash(path)))
		if err := snapshotDirectory(parent, true); err != nil {
			return err
		}
		if err := atomicSnapshotWrite(filepath.Join(dir, filepath.FromSlash(path)), files[path], 0o644); err != nil {
			return err
		}
	}
	for _, path := range paths {
		if body, exists := files[path]; exists {
			state.Files[path] = snapshotRecord{Hash: snapshotHash(body)}
		} else {
			delete(state.Files, path)
		}
	}
	return writeSnapshotState(statePath, state)
}

func snapshotName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:\x00")
}

func snapshotPath(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) > 2 || filepath.IsAbs(path) || filepath.ToSlash(filepath.Clean(path)) != path {
		return false
	}
	for _, part := range parts {
		if !snapshotName(part) {
			return false
		}
	}
	return true
}

func snapshotDirectory(dir string, create bool) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && create {
		return os.Mkdir(dir, 0o755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrSnapshotPath
	}
	return nil
}

// A missing file has an empty hash; empty file bytes still have a SHA-256 hash.
func snapshotFileHash(dir, path string) (string, error) {
	parent := filepath.Dir(filepath.Join(dir, filepath.FromSlash(path)))
	if parent != dir {
		if err := snapshotDirectory(parent, false); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return "", nil
			}
			return "", err
		}
	}
	target := filepath.Join(dir, filepath.FromSlash(path))
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > snapshotLimit {
		return "", ErrSnapshotPath
	}
	f, err := os.Open(target)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, snapshotLimit+1))
	if err != nil {
		return "", err
	}
	if n > snapshotLimit {
		return "", ErrSnapshotPath
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func snapshotHash(body []byte) string {
	h := sha256.Sum256(body)
	return hex.EncodeToString(h[:])
}

func readSnapshotState(path string) (snapshotState, error) {
	state := snapshotState{Format: 1, Files: map[string]snapshotRecord{}}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if !info.Mode().IsRegular() || info.Size() > snapshotStateLimit {
		return state, ErrSnapshotState
	}
	f, err := os.Open(path)
	if err != nil {
		return state, err
	}
	body, readErr := io.ReadAll(io.LimitReader(f, snapshotStateLimit+1))
	closeErr := f.Close()
	if readErr != nil {
		return state, readErr
	}
	if closeErr != nil {
		return state, closeErr
	}
	if len(body) > snapshotStateLimit || json.Unmarshal(body, &state) != nil || state.Format != 1 || state.Files == nil {
		return state, ErrSnapshotState
	}
	for path, record := range state.Files {
		if !snapshotPath(path) || !snapshotDigest(record.Hash) || !snapshotDigest(record.Pending) || (record.Hash == "" && record.Pending == "") || (record.Deleting && (!managedSnapshotPath(path) || record.Hash == "" || record.Pending != "")) {
			return state, ErrSnapshotState
		}
	}
	return state, nil
}

func snapshotDigest(hash string) bool {
	if hash == "" {
		return true
	}
	decoded, err := hex.DecodeString(hash)
	return err == nil && len(decoded) == sha256.Size
}

func writeSnapshotState(path string, state snapshotState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(body) > snapshotStateLimit {
		return ErrSnapshotState
	}
	if current, err := os.ReadFile(path); err == nil && string(current) == string(body) {
		return nil
	}
	return atomicSnapshotWrite(path, body, 0o600)
}

func atomicSnapshotWrite(path string, body []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return ErrSnapshotPath
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".mpack-snapshot-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(body); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("replace snapshot: %w", err)
	}
	return nil
}
