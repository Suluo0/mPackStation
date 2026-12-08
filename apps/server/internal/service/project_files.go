package service

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/blobstore"
	"mpackstation/internal/store"
)

// projectRootID is the one root id this host binds for a pack's selected instance directory.
// The startup sweep reads root ids out of the durable intents rather than recomputing them,
// so this is the shape every entry point shares rather than a lookup key.
func projectRootID(packID string) string {
	return store.NewScopedID("project-root", packID, "instance")
}

// OpenProjectFiles opens a durable file handle for an explicitly bound pack.
// The project owner reuses the handle and closes it after its work is stopped.
// This first file adapter deliberately claims no resource index readiness.
func (a *API) OpenProjectFiles(ctx context.Context, packID string) (*resourcefs.Project, error) {
	if a == nil || a.repo == nil {
		return nil, ErrUnavailable
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		return nil, err
	}
	if pack.InstanceDir == "" {
		return nil, ErrInvalidArgument
	}
	_, p, err := a.openBoundProject(ctx, packID, projectRootID(packID), filepath.Clean(pack.InstanceDir), true)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// openBoundProject is the only way this host obtains file access: it re-registers the
// binding it is about to use, so a directory that no longer matches the pack's selected
// instance is refused before any byte is read. The returned Root is the staging surface a
// recovery pass needs; ordinary callers own only the Project, whose Close releases both.
func (a *API) openBoundProject(ctx context.Context, packID, rootID, directory string, writable bool) (*resourcefs.Root, *resourcefs.Project, error) {
	if a == nil || a.repo == nil || packID == "" || rootID == "" || !filepath.IsAbs(directory) {
		return nil, nil, ErrInvalidArgument
	}
	root, err := blobstore.OpenProjectRoot(directory, resourcefs.Options{Writable: writable, MaxFileBytes: modContentMaxJarBytes, WriteAllowed: projectFileWritable})
	if err != nil {
		return nil, nil, err
	}
	if err = a.repo.RegisterProjectRoot(ctx, store.ProjectRootRecord{PackID: packID, ID: rootID, Directory: directory, Writable: writable, CreatedAt: a.now().UnixMilli()}); err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	journal, err := store.NewProjectFileJournal(a.repo, packID, rootID, a.now)
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	p, err := resourcefs.NewFileProject(rootID, root, journal)
	if err != nil {
		_ = root.Close()
		return nil, nil, err
	}
	return root, p, nil
}

func projectFileWritable(name string) bool {
	first := strings.ToLower(strings.SplitN(name, "/", 2)[0])
	switch first {
	case "mods", "libraries", "versions", "natives", ".git", "logs", "crash-reports", "cache", "caches", "saves", "screenshots":
		return false
	default:
		return true
	}
}
