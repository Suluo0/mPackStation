package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

const projectExternalObservationBatch = 12
const projectExternalObservationMaxBytes = 16 << 20

type projectExternalObservationResult struct {
	After                                  store.ProjectObservationCursor
	Checked, Changed, Removed, Unavailable int
}

func (a *API) observeExternalProjectFiles(ctx context.Context, after store.ProjectObservationCursor) (projectExternalObservationResult, error) {
	var result projectExternalObservationResult
	result.After = after
	rows, err := a.repo.ProjectObservationCandidates(ctx, after, projectExternalObservationBatch)
	if err != nil {
		return result, err
	}
	if len(rows) == 0 {
		result.After = store.ProjectObservationCursor{}
		return result, nil
	}
	var bound *boundProjectFiles
	defer func() {
		if bound != nil {
			bound.Close()
		}
	}()
	for _, candidate := range rows {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		result.After = candidate.ProjectObservationCursor
		if !projectFileWritable(candidate.Path) {
			continue
		}
		if bound == nil || bound.packID != candidate.PackID || bound.rootID != candidate.RootID {
			if bound != nil {
				bound.Close()
			}
			bound, err = a.boundProjectFiles(ctx, candidate.PackID)
			if err != nil || bound.rootID != candidate.RootID {
				result.Unavailable++
				continue
			}
		}
		result.Checked++
		changed, removed, err := observeExternalProjectFile(ctx, bound, candidate.Entry)
		if err != nil {
			result.Unavailable++
			continue
		}
		if removed {
			result.Removed++
		} else if changed {
			result.Changed++
		}
	}
	return result, nil
}

func observeExternalProjectFile(ctx context.Context, b *boundProjectFiles, entry store.ProjectFileEntryRecord) (changed, removed bool, err error) {
	info, err := b.root.StatEntry(ctx, entry.Path)
	if errors.Is(err, os.ErrNotExist) {
		// Recheck absence through the same bound root. Permissions, links and
		// replacement by a directory must never retire a tracked file.
		if _, err = b.root.StatEntry(ctx, entry.Path); !errors.Is(err, os.ErrNotExist) {
			return false, false, errors.Join(resourcefs.ErrConflict, err)
		}
		var token [16]byte
		if _, err = rand.Read(token[:]); err != nil {
			return false, false, err
		}
		err = b.journal.ObserveExternalProjectDelete(ctx, b.rootID, entry, newID("observed-delete"), hex.EncodeToString(token[:]))
		return false, err == nil, err
	}
	if err != nil {
		return false, false, err
	}
	if info.Directory {
		return false, false, resourcefs.ErrPath
	}
	// The registered digest is authoritative even if a writer preserved both
	// modification time and length.
	file, err := b.root.InspectBounded(ctx, entry.Path, "", projectExternalObservationMaxBytes)
	if err != nil {
		return false, false, err
	}
	if file.Revision == entry.Revision {
		return false, false, nil
	}
	key := newID("external-observation")
	payload := projectFileFingerprint([]byte(entry.Path + "\x00" + entry.Revision + "\x00" + file.Revision))
	_, _, err = b.journal.RegisterObservedEntries(ctx, b.rootID, key, payload, []store.ProjectObservedEntry{{
		Path: entry.Path, PreviousRevision: entry.Revision, File: file,
	}})
	return err == nil, false, err
}
