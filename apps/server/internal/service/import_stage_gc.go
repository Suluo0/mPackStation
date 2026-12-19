package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

var frozenImportStageName = regexp.MustCompile(`^mpack-import-[0-9]+$`)
var errImportStageIdentity = errors.New("import stage identity no longer matches its receipt")

type importStageCommit func(action func(context.Context, *store.Repository) error, restore func() error) (bool, error)

func (a *API) collectExpiredImportStages(ctx context.Context, execution *task.Execution, authority *task.CommitAuthority, version string, cutoff int64) (int, error) {
	stages, err := a.repo.ListCollectibleImportStages(ctx, cutoff)
	if err != nil || len(stages) == 0 {
		return 0, err
	}
	if a.dataDir == "" {
		return 0, ErrUnavailable
	}
	data, err := os.OpenRoot(a.dataDir)
	if err != nil {
		return 0, err
	}
	defer data.Close()
	info, err := data.Lstat("tmp")
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return 0, ErrInvalidArgument
	}
	root, err := data.OpenRoot("tmp")
	if err != nil {
		return 0, err
	}
	defer root.Close()

	collected := 0
	var failures []error
	for _, stage := range stages {
		if err := ctx.Err(); err != nil {
			return collected, errors.Join(append(failures, err)...)
		}
		commit := a.importStageCommit(ctx, execution, authority, version, stage, cutoff)
		ok, err := a.collectImportStage(ctx, root, stage, cutoff, commit)
		if err != nil {
			failures = append(failures, err)
		} else if ok {
			collected++
		}
	}
	return collected, errors.Join(failures...)
}

func (a *API) importStageCommit(ctx context.Context, execution *task.Execution, authority *task.CommitAuthority, version string, stage store.ImportStageForGC, cutoff int64) importStageCommit {
	return func(action func(context.Context, *store.Repository) error, restore func() error) (bool, error) {
		applied := false
		err := execution.CommitEffect(ctx, authority, version, func(commitCtx context.Context, repo *store.Repository) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			eligible, err := repo.ImportStageStillCollectible(commitCtx, stage, cutoff)
			if err != nil {
				return err
			}
			if !eligible {
				if restore != nil {
					return restore()
				}
				return nil
			}
			applied = true
			return action(commitCtx, repo)
		})
		return applied && err == nil, err
	}
}

func (a *API) collectImportStage(ctx context.Context, root *os.Root, stage store.ImportStageForGC, cutoff int64, commit importStageCommit) (bool, error) {
	name, relErr := filepath.Rel(importStageDirectory(a.dataDir), stage.Path)
	receipt := store.NewScopedID("import-stage-gc", stage.ID, stage.SHA256)
	detach := func(reason, retained string) func(context.Context, *store.Repository) error {
		return func(ctx context.Context, repo *store.Repository) error {
			if reason != "" {
				if err := repo.AddAudit(ctx, receipt, "", "import.stage_retained", stage.ID, map[string]string{
					"original_path": stage.Path, "retained_path": retained, "reason": reason,
				}, a.now().UnixMilli()); err != nil {
					return err
				}
			}
			return repo.ForgetCollectedImportStage(ctx, stage, cutoff)
		}
	}
	if relErr != nil || !frozenImportStageName.MatchString(name) {
		_, err := commit(detach("unowned_path", stage.Path), nil)
		return false, err
	}

	return collectVerifiedCacheEntry(ctx, root, importStageDirectory(a.dataDir), name, receipt, stage.SHA256, -1, commit, detach)
}

// Use the same verified move, second hash and no-replace restoration protocol
// for import files and content-addressed cache receipts. Hashing never holds
// the task's commit transaction.
func collectVerifiedCacheEntry(ctx context.Context, root *os.Root, dir, name, receipt, digest string, size int64, commit importStageCommit, detach func(string, string) func(context.Context, *store.Repository) error) (bool, error) {
	vault := "." + receipt
	private := filepath.Join(vault, "archive")
	// A deterministic recovery name allows an interrupted move to be resumed
	// using the original preview receipt and its reference checks.
	if info, err := root.Lstat(vault); err == nil && !info.IsDir() {
		_, err := commit(detach("invalid_recovery_location", filepath.Join(dir, vault)), nil)
		return false, err
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	_, err := root.Lstat(private)
	if errors.Is(err, os.ErrNotExist) {
		current, err := inspectCollectibleImportFile(ctx, root, name, digest)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return commit(detach("", ""), nil)
		case errors.Is(err, errImportStageIdentity) || err == nil && size >= 0 && current.Size() != size:
			_, err := commit(detach("input_identity_changed", filepath.Join(dir, name)), nil)
			return false, err
		case err != nil:
			return false, err
		}
		applied, err := commit(func(_ context.Context, _ *store.Repository) error {
			if err := checkImportStageIdentity(root, name, current); err != nil {
				return err
			}
			if err := root.Mkdir(vault, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			if info, err := root.Lstat(vault); err != nil || !info.IsDir() {
				return errors.Join(errImportStageIdentity, err)
			}
			if _, err := root.Lstat(private); !errors.Is(err, os.ErrNotExist) {
				return errors.Join(errImportStageIdentity, err)
			}
			return root.Rename(name, private)
		}, nil)
		if err != nil || !applied {
			return false, err
		}
	} else if err != nil {
		return false, err
	}

	// Hash the isolated entry outside the writer lock. Even if a different
	// inode entered the source path during the move, it is never unlinked.
	staged, err := inspectCollectibleImportFile(ctx, root, private, digest)
	if errors.Is(err, errImportStageIdentity) || err == nil && size >= 0 && staged.Size() != size {
		_, err := commit(func(ctx context.Context, repo *store.Repository) error {
			retained, err := restoreImportStage(root, name, private)
			if err != nil {
				return err
			}
			return detach("input_identity_changed", filepath.Join(dir, retained))(ctx, repo)
		}, func() error {
			_, err := restoreImportStage(root, name, private)
			return err
		})
		return false, err
	}
	if err != nil {
		return false, err
	}
	applied, err := commit(func(ctx context.Context, repo *store.Repository) error {
		if err := checkImportStageIdentity(root, private, staged); err != nil {
			return err
		}
		if err := root.Remove(private); err != nil {
			return err
		}
		_ = root.Remove(vault)
		return detach("", "")(ctx, repo)
	}, func() error {
		_, err := restoreImportStage(root, name, private)
		return err
	})
	return applied, err
}

func inspectCollectibleImportFile(ctx context.Context, root *os.Root, name, expected string) (os.FileInfo, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > importArchiveMaxBytes {
		return nil, errImportStageIdentity
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !sameImportStageFile(info, opened) {
		return nil, errors.Join(errImportStageIdentity, err)
	}
	hash := sha256.New()
	buf := make([]byte, 128*1024)
	reader := io.LimitReader(file, importArchiveMaxBytes+1)
	var size int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := reader.Read(buf)
		_, _ = hash.Write(buf[:n])
		size += int64(n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if size != opened.Size() || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
		return nil, errImportStageIdentity
	}
	return opened, checkImportStageIdentity(root, name, opened)
}

func checkImportStageIdentity(root *os.Root, name string, expected os.FileInfo) error {
	current, err := root.Lstat(name)
	if err != nil || !sameImportStageFile(expected, current) {
		return errors.Join(errImportStageIdentity, err)
	}
	return nil
}

func sameImportStageFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && b.Mode().IsRegular() && os.SameFile(a, b) &&
		a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func restoreImportStage(root *os.Root, original, private string) (string, error) {
	info, err := root.Lstat(private)
	if err != nil {
		return private, err
	}
	if !info.Mode().IsRegular() {
		return private, nil
	}
	if err := root.Link(private, original); err != nil {
		// Keep the private copy when a new file already occupies the old name
		// or the filesystem cannot create a no-replace hard link.
		return private, nil
	}
	if err := root.Remove(private); err != nil {
		return original, err
	}
	_ = root.Remove(filepath.Dir(private))
	return original, nil
}
