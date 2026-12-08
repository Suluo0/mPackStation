package blobstore

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// SnapshotConflict carries the exact bytes and witnesses used in a decision.
// It is internal storage data; service determines which paths can be imported.
type SnapshotConflict struct {
	Path          string
	DiskHash      string
	WorkspaceHash string
	DiskExists    bool
	Disk          []byte
	Workspace     []byte
}

// InspectSnapshotConflicts is read-only, including when no baseline exists.
func InspectSnapshotConflicts(ctx context.Context, dir, stateDir, key string, files map[string][]byte) ([]SnapshotConflict, error) {
	return inspectSnapshotConflicts(ctx, dir, stateDir, key, files, false)
}

// InspectManagedSnapshotConflicts includes externally edited obsolete exports
// that would otherwise be pruned by SyncManagedSnapshots.
func InspectManagedSnapshotConflicts(ctx context.Context, dir, stateDir, key string, files map[string][]byte) ([]SnapshotConflict, error) {
	return inspectSnapshotConflicts(ctx, dir, stateDir, key, files, true)
}

func inspectSnapshotConflicts(ctx context.Context, dir, stateDir, key string, files map[string][]byte, managed bool) ([]SnapshotConflict, error) {
	if len(key) != 64 || !snapshotDigest(key) {
		return nil, ErrSnapshotPath
	}
	if err := snapshotDirectory(dir, false); err != nil {
		return nil, err
	}
	if err := snapshotDirectory(stateDir, false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	state, err := readSnapshotState(filepath.Join(stateDir, key+".json"))
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(files))
	for path := range files {
		if !snapshotPath(path) {
			return nil, ErrSnapshotPath
		}
		paths = append(paths, path)
	}
	if managed {
		for path := range state.Files {
			if _, exists := files[path]; !exists && managedSnapshotPath(path) {
				paths = append(paths, path)
			}
		}
	}
	sort.Strings(paths)
	out := []SnapshotConflict{}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body, exists, err := ReadSnapshot(ctx, dir, path)
		if err != nil {
			return nil, err
		}
		hash := ""
		if exists {
			hash = snapshotHash(body)
		}
		previous := state.Files[path]
		workspace, known := files[path]
		wanted := ""
		if known {
			wanted = snapshotHash(workspace)
		} else {
			if !exists || hash == previous.Hash || hash == previous.Pending {
				continue
			}
			out = append(out, SnapshotConflict{Path: path, DiskHash: hash, DiskExists: true, Disk: body})
			continue
		}
		if hash == wanted || (exists && (hash == previous.Hash || hash == previous.Pending)) || (!exists && (previous.Hash == "" || (managed && previous.Deleting))) {
			continue
		}
		out = append(out, SnapshotConflict{Path: path, DiskHash: hash, WorkspaceHash: wanted, DiskExists: exists, Disk: body, Workspace: files[path]})
	}
	return out, nil
}

// ReadSnapshot rejects links, non-files and oversized files. The returned hash
// must be derived from these bytes, never from a second racing filesystem read.
func ReadSnapshot(ctx context.Context, dir, path string) ([]byte, bool, error) {
	if !snapshotPath(path) {
		return nil, false, ErrSnapshotPath
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if err := snapshotDirectory(dir, false); err != nil {
		return nil, false, err
	}
	parent := filepath.Dir(filepath.Join(dir, filepath.FromSlash(path)))
	if parent != dir {
		if err := snapshotDirectory(parent, false); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, nil
			}
			return nil, false, err
		}
	}
	target := filepath.Join(dir, filepath.FromSlash(path))
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Size() > snapshotLimit {
		return nil, false, ErrSnapshotPath
	}
	f, err := os.Open(target)
	if err != nil {
		return nil, false, err
	}
	body, readErr := io.ReadAll(io.LimitReader(f, snapshotLimit+1))
	closeErr := f.Close()
	if readErr != nil {
		return nil, false, readErr
	}
	if closeErr != nil {
		return nil, false, closeErr
	}
	if len(body) > snapshotLimit {
		return nil, false, ErrSnapshotPath
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return body, true, nil
}

// BackupSnapshot durably preserves exact bytes under a content address outside
// the instance Git tree. Existing addresses are checked instead of overwritten.
func BackupSnapshot(ctx context.Context, backupDir string, body []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(body) > snapshotLimit {
		return "", ErrSnapshotPath
	}
	if err := snapshotDirectory(backupDir, true); err != nil {
		return "", err
	}
	hash := snapshotHash(body)
	path := hash + ".bin"
	existing, exists, err := ReadSnapshot(ctx, backupDir, path)
	if err != nil {
		return "", err
	}
	if exists {
		if snapshotHash(existing) != hash {
			return "", ErrSnapshotState
		}
		return hash, nil
	}
	if err := atomicSnapshotWrite(filepath.Join(backupDir, path), body, 0o600); err != nil {
		return "", err
	}
	return hash, nil
}

// AuthorizeSnapshotResolution adopts only disk witnesses approved in a durable
// application transaction. It writes the private baseline, not business files.
// The ordinary SyncSnapshots can then finish the export, including after exit.
// Current workspace bytes also count as done, making journal replay idempotent.
func AuthorizeSnapshotResolution(ctx context.Context, dir, stateDir, key string, targets map[string]string, files map[string][]byte) error {
	return authorizeSnapshotResolution(ctx, dir, stateDir, key, targets, files, false)
}

// AuthorizeManagedSnapshotResolution can also approve deleting a formerly owned
// export. Unknown paths still cannot be claimed by a deletion decision.
func AuthorizeManagedSnapshotResolution(ctx context.Context, dir, stateDir, key string, targets map[string]string, files map[string][]byte) error {
	return authorizeSnapshotResolution(ctx, dir, stateDir, key, targets, files, true)
}

func authorizeSnapshotResolution(ctx context.Context, dir, stateDir, key string, targets map[string]string, files map[string][]byte, managed bool) error {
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
	observed := map[string]string{}
	conflicts := []string{}
	for path, approved := range targets {
		previous := state.Files[path]
		if _, known := files[path]; !known && !(managed && managedSnapshotPath(path) && (previous.Hash != "" || previous.Pending != "")) {
			return &SnapshotConflictError{Paths: []string{path}}
		}
		if !snapshotPath(path) || !snapshotDigest(approved) {
			return ErrSnapshotPath
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		hash, err := snapshotFileHash(dir, path)
		if err != nil {
			return err
		}
		current, known := files[path]
		if hash != approved && !(known && hash == snapshotHash(current)) && !(!known && hash == "") {
			conflicts = append(conflicts, path)
		}
		observed[path] = hash
	}
	if len(conflicts) > 0 {
		sort.Strings(conflicts)
		return &SnapshotConflictError{Paths: conflicts}
	}
	for path, hash := range observed {
		state.Files[path] = snapshotRecord{Hash: hash}
		if hash == "" {
			delete(state.Files, path)
		}
	}
	return writeSnapshotState(statePath, state)
}
