package service

import (
	"context"
	"testing"

	"mpackstation/internal/store"
	"mpackstation/internal/task"
)

func TestProjectMoveAfterParseQueuesNewPathWithStableIdentity(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := context.Background()
	file := f.save(t, "first", "", projectTestRecipe)
	old, _, err := f.app.repo.ProjectFileIdentitiesByPaths(ctx, f.packID, store.NewScopedID("project-root", f.packID, "instance"), []string{file.Path})
	if err != nil {
		t.Fatal(err)
	}
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	moved, err := f.files.Rename(ctx, "move", file.Path, "data/demo/recipes/renamed.json", file.Revision)
	if err != nil {
		t.Fatal(err)
	}
	f.dispatch(t)
	f.run(t, task.StatusSucceeded)
	current, _, err := f.app.repo.ProjectFileIdentitiesByPaths(ctx, f.packID, store.NewScopedID("project-root", f.packID, "instance"), []string{moved.Path})
	if err != nil {
		t.Fatal(err)
	}
	if current[moved.Path].EntryID != old[file.Path].EntryID || !current[moved.Path].Indexed {
		t.Fatal(current)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses WHERE path='data/demo/recipes/renamed.json'`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM content_definitions d JOIN project_file_parses p ON p.pack_id=d.pack_id AND p.run_id=d.run_id JOIN content_keys k ON k.pack_id=d.pack_id AND k.id=d.key_id WHERE k.resource_key='demo:renamed'`, 1)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE path='data/demo/recipes/test.json' AND status='superseded'`, 1)
	if _, err = f.files.Rename(ctx, "move", file.Path, moved.Path, file.Revision); err != nil {
		t.Fatal(err)
	}
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes`, 2)
	if err = store.CheckIntegrity(f.db); err != nil {
		t.Fatal(err)
	}
}

func TestProjectMoveAfterDispatchDoesNotReuseOldPathTask(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := context.Background()
	file := f.save(t, "first", "", projectTestRecipe)
	f.dispatch(t)
	if _, err := f.files.Rename(ctx, "move", file.Path, "data/demo/recipes/renamed.json", file.Revision); err != nil {
		t.Fatal(err)
	}
	f.dispatch(t)
	projectIndexCount(t, f.db, `SELECT count(*) FROM tasks WHERE kind='index'`, 2)
	f.run(t, task.StatusSucceeded)
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses WHERE path='data/demo/recipes/test.json'`, 0)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses WHERE path='data/demo/recipes/renamed.json'`, 1)
}

func TestProjectDeleteAfterDispatchRetiresOldTaskWithoutReadingGoneFile(t *testing.T) {
	f := newProjectIndexFixture(t)
	ctx := context.Background()
	file := f.save(t, "first", "", projectTestRecipe)
	f.dispatch(t)
	if _, err := f.files.Delete(ctx, "delete", file.Path, file.Revision); err != nil {
		t.Fatal(err)
	}
	f.run(t, task.StatusSucceeded)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_parses`, 0)
	projectIndexCount(t, f.db, `SELECT count(*) FROM project_file_changes WHERE status='superseded'`, 1)
}
