package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
	"sync"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

var directoryCreateLocks [64]sync.Mutex

func lockDirectoryCreate(pack, root, path string) func() {
	key := fnv.New32a()
	_, _ = key.Write([]byte(pack + "\x00" + root + "\x00" + strings.ToLower(path)))
	lock := &directoryCreateLocks[key.Sum32()%uint32(len(directoryCreateLocks))]
	lock.Lock()
	return lock.Unlock
}

func (a *API) createProjectDirectory(ctx context.Context, b *boundProjectFiles, target string, in CreateProjectFileInput) (ProjectFileEntry, bool, error) {
	unlock := lockDirectoryCreate(b.packID, b.rootID, target)
	defer unlock()
	payload := projectFileFingerprint([]byte("directory\x00" + target))
	stored, ambiguous, err := b.repo.ProjectFileDirectoryByOrigin(ctx, b.packID, b.rootID, in.IdempotencyKey)
	if err != nil {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}
	if ambiguous || (stored != nil && stored.PayloadSHA256 != payload) {
		return ProjectFileEntry{}, false, projectFileIdempotencyConflict(in.IdempotencyKey)
	}
	if stored != nil {
		return projectFileDirectoryEntry(*stored), true, nil
	}
	if existing, err := b.repo.ProjectFileDirectoryByPath(ctx, b.packID, b.rootID, target); err == nil {
		return projectFileDirectoryEntry(existing), true, nil
	} else if !errors.Is(err, store.ErrProjectFileDirectoryNotFound) {
		return ProjectFileEntry{}, false, projectFileFailure(err)
	}

	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return ProjectFileEntry{}, false, err
	}
	intent, reused, err := b.journal.PrepareDirectoryCreate(ctx, b.rootID, in.IdempotencyKey, target, payload, hex.EncodeToString(token[:]))
	if errors.Is(err, store.ErrProjectFileDirectoryConflict) {
		return ProjectFileEntry{}, false, projectFileIdempotencyConflict(in.IdempotencyKey)
	}
	if err != nil {
		return ProjectFileEntry{}, false, b.writeFailure(ctx, target, "", err)
	}
	registered, err := finishProjectDirectory(ctx, b, intent)
	if errors.Is(err, resourcefs.ErrConflict) {
		return ProjectFileEntry{}, false, projectFileTargetConflict(projectTargetExists)
	}
	if err != nil {
		return ProjectFileEntry{}, false, b.writeFailure(ctx, target, "", err)
	}
	return projectFileDirectoryEntry(registered), reused, nil
}

func finishProjectDirectory(ctx context.Context, b *boundProjectFiles, intent store.DirectoryCreateIntent) (store.ProjectFileDirectoryRecord, error) {
	if intent.Status == "conflict" {
		return store.ProjectFileDirectoryRecord{}, resourcefs.ErrConflict
	}
	if intent.Status == "prepared" {
		if _, err := b.root.CreateDirectoryWithReceipt(ctx, intent.Path, intent.Proof); err != nil {
			if errors.Is(err, resourcefs.ErrConflict) || errors.Is(err, resourcefs.ErrPath) {
				if recordErr := b.journal.ConflictDirectoryCreate(ctx, intent); recordErr != nil {
					return store.ProjectFileDirectoryRecord{}, recordErr
				}
			}
			return store.ProjectFileDirectoryRecord{}, err
		}
	}
	registered, err := b.journal.FinishDirectoryCreate(ctx, intent)
	if err != nil {
		return store.ProjectFileDirectoryRecord{}, err
	}
	_ = b.root.RemoveDirectoryReceipt(intent.Path, intent.Proof)
	return registered, nil
}

func (a *API) recoverDirectoryCreates(ctx context.Context) error {
	intents, err := a.repo.PendingDirectoryCreates(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, intent := range intents {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		b, err := a.boundProjectFiles(ctx, intent.PackID)
		if err == nil {
			unlock := lockDirectoryCreate(intent.PackID, intent.RootID, intent.Path)
			_, err = finishProjectDirectory(ctx, b, intent)
			unlock()
			b.Close()
		}
		if err != nil && !errors.Is(err, resourcefs.ErrConflict) && !errors.Is(err, resourcefs.ErrPath) {
			failures = append(failures, fmt.Errorf("restore directory create %s: %w", intent.ID, err))
		}
	}
	return errors.Join(failures...)
}
