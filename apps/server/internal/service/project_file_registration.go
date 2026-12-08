package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"strings"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"mpackstation/internal/store"
)

// RegisterProjectFilesInput names one explicit bounded batch in one directory.
type RegisterProjectFilesInput struct {
	DirectoryID string   `json:"directoryId"`
	Names       []string `json:"names"`
}

// ProjectFileRegistrationResult contains observed entries, never index readiness.
type ProjectFileRegistrationResult struct {
	Items  []ProjectFileEntry `json:"items"`
	Reused bool               `json:"reused"`
}

// RegisterProjectFiles hashes existing bytes through resourcefs and persists
// admission facts without saving or rewriting those bytes.
func (a *API) RegisterProjectFiles(ctx context.Context, packID, key string, input RegisterProjectFilesInput) (ProjectFileRegistrationResult, error) {
	var out ProjectFileRegistrationResult
	if key == "" || len(key) > 128 || len(input.Names) < 1 || len(input.Names) > 20 {
		return out, projectFileInvalidArgument("请选择1到20个条目，并提供操作凭证")
	}
	seen := map[string]bool{}
	for _, name := range input.Names {
		if strings.ContainsAny(name, "/\\") || resourcefs.ValidatePath(name) != nil || seen[strings.ToLower(name)] {
			return out, projectFileInvalidArgument("条目名称无效或重复")
		}
		seen[strings.ToLower(name)] = true
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	b, err := a.boundProjectFiles(ctx, packID)
	if err != nil {
		return out, err
	}
	defer b.Close()
	encoded, _ := json.Marshal(input)
	payload := projectFileFingerprint(encoded)
	receipt, reused, err := b.journal.RegistrationReceipt(ctx, b.rootID, key, payload)
	if err != nil {
		return out, registrationFailure(key, err)
	}
	parent, err := b.parentDirectory(ctx, input.DirectoryID)
	if err != nil {
		return out, err
	}
	// Resolve receipt paths from the same bound parent before returning a replay.
	names := make([]string, 0, len(input.Names))
	for _, name := range input.Names {
		names = append(names, path.Join(parent, name))
	}
	if !reused {
		prior, _, err := b.repo.ProjectFileIdentitiesByPaths(ctx, b.packID, b.rootID, names)
		if err != nil {
			return out, projectFileFailure(err)
		}
		// Fetch only explicitly requested entries; this does not load a directory level.
		entries := make([]store.ProjectObservedEntry, 0, len(names))
		var used int64
		for _, name := range names {
			// A one-name lookup also validates directory/link shape beneath the root.
			entry, err := b.root.StatEntry(ctx, name)
			if err != nil {
				return out, registrationFailure(key, err)
			}
			if !entry.Directory && !projectFileWritable(name) {
				return out, projectFileFailure(resourcefs.ErrReadOnly)
			}
			observed := store.ProjectObservedEntry{Path: name, Directory: entry.Directory, File: resourcefs.File{Path: name, ModifiedAt: entry.ModifiedAt}}
			if !entry.Directory {
				budget := min(int64(16<<20), int64(64<<20)-used)
				if entry.Size > budget {
					return out, projectFileFailure(resourcefs.ErrTooLarge)
				}
				if budget == 0 {
					budget = 1
				}
				file, err := b.root.InspectBounded(ctx, name, "", budget)
				if err != nil {
					return out, registrationFailure(key, err)
				}
				used += file.Size
				if used > 64<<20 {
					return out, projectFileFailure(resourcefs.ErrTooLarge)
				}
				observed.File = file
				observed.PreviousRevision = prior[name].Revision
			}
			entries = append(entries, observed)
		}
		receipt, reused, err = b.journal.RegisterObservedEntries(ctx, b.rootID, key, payload, entries)
		if err != nil {
			return out, registrationFailure(key, err)
		}
	}
	files := map[string]store.ProjectFileEntryRecord{}
	dirs := map[string]store.ProjectFileDirectoryRecord{}
	for _, file := range receipt.Files {
		files[file.Path] = file
	}
	for _, dir := range receipt.Directories {
		dirs[dir.Path] = dir
	}
	out.Items = make([]ProjectFileEntry, 0, len(names))
	out.Reused = reused
	for _, name := range names {
		if file, ok := files[name]; ok {
			out.Items = append(out.Items, projectFileEntryFromRecord(file, file.Size, iso(file.ModifiedAt)))
			continue
		}
		if dir, ok := dirs[name]; ok {
			id := dir.DirectoryID
			out.Items = append(out.Items, ProjectFileEntry{Kind: "directory", DirectoryID: &id, Path: name, Name: path.Base(name), ModifiedAt: iso(receipt.DirectoryModifiedAt[name]), Writable: projectFileWritable(name)})
			continue
		}
		return ProjectFileRegistrationResult{}, ErrUnavailable
	}
	return out, nil
}

func registrationFailure(key string, err error) error {
	if errors.Is(err, store.ErrProjectFileRegistrationKeyConflict) {
		return projectFileIdempotencyConflict(key)
	}
	if errors.Is(err, resourcefs.ErrConflict) {
		return &DomainError{Status: 409, Code: "state_conflict", Message: "条目在登记期间发生变化，请刷新后重试", Wrapped: err}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &DomainError{Status: 408, Code: "request_canceled", Message: "登记读取超时，请使用原操作凭证重试", Wrapped: err}
	}
	if os.IsNotExist(err) {
		return &DomainError{Status: 404, Code: "project_file_entry_not_found", Message: "所选条目已不存在，请刷新目录", Wrapped: err}
	}
	return projectFileFailure(err)
}
