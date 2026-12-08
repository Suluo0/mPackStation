package service

import (
	"context"
	"encoding/json"
	"testing"

	"mpackstation/internal/store"
)

func TestVCSWorkbenchFoldersSnapshotRestoreAndLegacyPreservation(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	root, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: "科技"}, "root")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", ParentID: &root.ID, Name: "机器"}, "child")
	if err != nil {
		t.Fatal(err)
	}
	pack, err := a.repo.GetPack(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	files, err := a.collectVCSFiles(ctx, pack)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot PackLog
	if err := json.Unmarshal(files[packLogFile], &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Folders == nil || len(*snapshot.Folders) != 2 {
		t.Fatalf("empty folders omitted from Git: %#v", snapshot.Folders)
	}
	if _, err := a.RenameWorkbenchFolder(ctx, packID, child.ID, "变化后", "rename"); err != nil {
		t.Fatal(err)
	}
	preview, object, err := a.previewVCSManifest(ctx, packID, files[packLogFile])
	if err != nil || !preview.Supported || !preview.Changed || object.manifest == nil || !object.manifest.restoreFolders {
		t.Fatalf("preview: %#v %v", preview, err)
	}
	if err := a.prepareVCSManifest(ctx, object.manifest); err != nil {
		t.Fatal(err)
	}
	apply := func() error {
		return a.repo.WithTx(ctx, func(tx *store.Repository) error {
			b := *a
			b.repo = tx
			return b.applyVCSManifest(ctx, object.manifest, pack, "restore")
		})
	}
	// Failure after folder replacement rolls back folder names together with
	// the rest of the manifest, rather than leaving a partial Git restoration.
	if _, err := db.Exec(`CREATE TRIGGER refuse_folder_manifest BEFORE UPDATE ON packs BEGIN SELECT RAISE(ABORT,'fixture rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err == nil {
		t.Fatal("restore failure ignored")
	}
	current, err := a.repo.GetWorkbenchFolder(ctx, packID, child.ID)
	if err != nil || current.Name != "变化后" {
		t.Fatalf("partial restore: %#v %v", current, err)
	}
	if _, err := db.Exec(`DROP TRIGGER refuse_folder_manifest`); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	current, err = a.repo.GetWorkbenchFolder(ctx, packID, child.ID)
	if err != nil || current.Name != "机器" || current.ParentID != root.ID || current.CategoryKey != child.CategoryKey {
		t.Fatalf("hierarchy not restored: %#v %v", current, err)
	}
	// Older manifests have no directory field and preserve current directories.
	snapshot.Folders = nil
	body, _ := json.Marshal(snapshot)
	preview, object, err = a.previewVCSManifest(ctx, packID, body)
	if err != nil || !preview.Supported || object.manifest.restoreFolders {
		t.Fatalf("legacy: %#v %v", preview, err)
	}
}

func TestVCSWorkbenchFoldersRejectCyclesScopeAndDuplicateIdentity(t *testing.T) {
	a, _, packID := p6Fixture(t)
	ctx := context.Background()
	parent := "wdir-parent"
	otherParent := "wdir-other"
	base := WorkbenchFolder{ID: parent, Area: "items", Name: "目录"}
	for _, input := range [][]WorkbenchFolder{
		{base, base},
		{{ID: parent, Area: "items", Name: "目录", ParentID: &parent}},
		{{ID: parent, Area: "items", Name: "目录", ParentID: &otherParent}},
		{base, {ID: otherParent, Area: "mods", ParentID: &parent, Name: "跨分组", CategoryKey: otherParent}},
		{base, {ID: otherParent, Area: "items", Name: "目录"}},
		{{ID: parent, Area: "mods", Name: "目录"}},
	} {
		if _, valid, err := a.vcsWorkbenchFolderRecords(ctx, packID, input); err != nil || valid {
			t.Fatalf("malformed accepted: %#v %v", input, err)
		}
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "Other folders", MCVersion: "1.20.1", Loader: "fabric"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := a.CreateWorkbenchFolder(ctx, other.ID, CreateWorkbenchFolderInput{Area: "items", Name: "另一个项目"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	if _, valid, err := a.vcsWorkbenchFolderRecords(ctx, packID, []WorkbenchFolder{folder}); err != nil || valid {
		t.Fatal("cross-pack identity accepted", err)
	}
	root := WorkbenchFolder{ID: parent, Area: "items", Name: "父目录"}
	child := WorkbenchFolder{ID: otherParent, Area: "items", ParentID: &parent, Name: "子目录"}
	rows, valid, err := a.vcsWorkbenchFolderRecords(ctx, packID, []WorkbenchFolder{child, root})
	if err != nil || !valid || len(rows) != 2 || rows[0].ID != parent || rows[1].ParentID != parent {
		t.Fatalf("order: %#v %v %v", rows, valid, err)
	}
}
