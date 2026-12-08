package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mpackstation/internal/store"
)

func TestDirectoryCreationRecoversRegistrationFailureAndRejectsForeignDirectory(t *testing.T) {
	f := newProjectFileFixture(t)
	ctx := context.Background()
	in := CreateProjectFileInput{IdempotencyKey: "dir-recover", Kind: "directory", Name: "recover-me"}
	mustExec(t, f.db, `CREATE TRIGGER test_refuse_dir_registration BEFORE INSERT ON project_file_directories
		WHEN NEW.path='recover-me' BEGIN SELECT RAISE(ABORT,'injected directory registration failure'); END`)
	if _, _, err := f.app.CreateProjectFile(ctx, f.packID, in); err == nil {
		t.Fatal("expected database error after the filesystem commit")
	}
	contents, err := os.ReadDir(filepath.Join(f.dir, "recover-me"))
	if err != nil || len(contents) != 1 || !strings.HasPrefix(contents[0].Name(), ".resourcefs-") {
		t.Fatalf("missing directory proof: %v, %v", contents, err)
	}
	if _, err := f.app.repo.ProjectFileDirectoryByPath(ctx, f.packID, f.rootID, "recover-me"); !errors.Is(err, store.ErrProjectFileDirectoryNotFound) {
		t.Fatalf("directory recorded before acknowledgement: %v", err)
	}
	intents, err := f.app.repo.PendingDirectoryCreates(ctx)
	if err != nil || len(intents) != 1 || intents[0].ID != in.IdempotencyKey {
		t.Fatalf("missing durable intent: %+v, %v", intents, err)
	}
	mustExec(t, f.db, `DROP TRIGGER test_refuse_dir_registration`)
	reopened := New(f.db)
	if _, err := reopened.RecoverProjectFiles(ctx); err != nil {
		t.Fatal(err)
	}
	directory, reused, err := reopened.CreateProjectFile(ctx, f.packID, in)
	if err != nil || !reused || directory.DirectoryID == nil {
		t.Fatalf("same key replay = %+v, %t, %v", directory, reused, err)
	}
	if contents, err := os.ReadDir(filepath.Join(f.dir, "recover-me")); err != nil || len(contents) != 0 {
		t.Fatalf("recovery marker was not cleaned up: %v, %v", contents, err)
	}

	journal, err := store.NewProjectFileJournal(reopened.repo, f.packID, f.rootID, reopened.now)
	if err != nil {
		t.Fatal(err)
	}
	foreign := CreateProjectFileInput{IdempotencyKey: "foreign-key", Kind: "directory", Name: "foreign"}
	if _, _, err := journal.PrepareDirectoryCreate(ctx, f.rootID, foreign.IdempotencyKey, foreign.Name,
		projectFileFingerprint([]byte("directory\x00"+foreign.Name)), strings.Repeat("0", 32)); err != nil {
		t.Fatal(err)
	}
	f.write(t, "foreign/keep.txt", []byte("outside project operation"))
	if _, err := reopened.RecoverProjectFiles(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reopened.CreateProjectFile(ctx, f.packID, foreign); err == nil {
		t.Fatal("recovery claimed a directory made outside the operation")
	}
	if body, err := os.ReadFile(filepath.Join(f.dir, "foreign", "keep.txt")); err != nil || string(body) != "outside project operation" {
		t.Fatal("recovery touched the foreign directory")
	}
	if _, err := reopened.repo.ProjectFileDirectoryByPath(ctx, f.packID, f.rootID, "foreign"); !errors.Is(err, store.ErrProjectFileDirectoryNotFound) {
		t.Fatalf("foreign directory registered: %v", err)
	}
}

func TestDirectoryCreationRecoversBeforeStageAndBeforePublication(t *testing.T) {
	for _, phase := range []string{"intent-only", "stage-without-proof", "stage-with-partial-proof", "stage-with-proof"} {
		t.Run(phase, func(t *testing.T) {
			f := newProjectFileFixture(t)
			ctx := t.Context()
			bound, err := f.app.boundProjectFiles(ctx, f.packID)
			if err != nil {
				t.Fatal(err)
			}
			bound.Close()
			journal, err := store.NewProjectFileJournal(f.app.repo, f.packID, f.rootID, f.app.now)
			if err != nil {
				t.Fatal(err)
			}
			in := CreateProjectFileInput{IdempotencyKey: "durable-create", Kind: "directory", Name: "recover-me"}
			proof := strings.Repeat("ab", 16)
			if _, _, err := journal.PrepareDirectoryCreate(ctx, f.rootID, in.IdempotencyKey, in.Name,
				projectFileFingerprint([]byte("directory\x00"+in.Name)), proof); err != nil {
				t.Fatal(err)
			}
			marker := ".resourcefs-" + proof + ".directory"
			staged := filepath.Join(f.dir, marker+"-stage")
			if phase != "intent-only" {
				if err := os.Mkdir(staged, 0o755); err != nil {
					t.Fatal(err)
				}
				if phase == "stage-with-partial-proof" || phase == "stage-with-proof" {
					body := proof
					if phase == "stage-with-partial-proof" {
						body = proof[:9]
					}
					if err := os.WriteFile(filepath.Join(staged, marker), []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			final := filepath.Join(f.dir, in.Name)
			if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("destination before recovery: %v", err)
			}
			reopened := New(f.db)
			if _, err := reopened.RecoverProjectFiles(ctx); err != nil {
				t.Fatal(err)
			}
			directory, reused, err := reopened.CreateProjectFile(ctx, f.packID, in)
			if err != nil || !reused || directory.DirectoryID == nil {
				t.Fatalf("replay: %+v, %t, %v", directory, reused, err)
			}
			if contents, err := os.ReadDir(final); err != nil || len(contents) != 0 {
				t.Fatalf("recovered directory: %v, %v", contents, err)
			}
			if _, err := os.Lstat(staged); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stage after recovery: %v", err)
			}
		})
	}
}
