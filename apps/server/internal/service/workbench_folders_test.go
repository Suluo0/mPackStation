package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWorkbenchFoldersNestedScopeAndStableMembership(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	root, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: "科技"}, "folder-root")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", ParentID: &root.ID, Name: "机器"}, "folder-child")
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentID == nil || *child.ParentID != root.ID || child.CategoryKey != child.ID {
		t.Fatalf("bad hierarchy: %#v", child)
	}
	other, err := a.CreatePack(ctx, CreatePackInput{Name: "Other folders", MCVersion: "1.20.1", Loader: "fabric"}, "other")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []CreateWorkbenchFolderInput{{Area: "mods", ParentID: &root.ID, Name: "cross"}, {Area: "items", ParentID: &root.ID, Name: "cross-area"}} {
		owner := packID
		if in.Area == "mods" {
			owner = other.ID
		}
		if _, err := a.CreateWorkbenchFolder(ctx, owner, in, "refuse"); !IsNotFound(err) {
			t.Fatalf("wrong parent accepted: %v", err)
		}
	}
	if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: "科技"}, "duplicate"); !IsConflict(err) {
		t.Fatal("duplicate", err)
	}
	if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: "机器"}, "other-parent"); err != nil {
		t.Fatal("same name under another parent", err)
	}
	if _, err := db.Exec(`INSERT INTO pack_mods(id,pack_id,source,display_name,file_name,status,category,added_at,updated_at) VALUES('folder-member',?,'local','Member','member.jar','disabled','',1,1)`, packID); err != nil {
		t.Fatal(err)
	}
	key := child.CategoryKey
	if _, err := a.UpdatePackMod(ctx, packID, "folder-member", UpdateModInput{Category: &key}, "move"); err != nil {
		t.Fatal(err)
	}
	renamed, err := a.RenameWorkbenchFolder(ctx, packID, child.ID, "工业机器", "rename")
	if err != nil || renamed.CategoryKey != child.CategoryKey || renamed.ParentID == nil || *renamed.ParentID != root.ID {
		t.Fatalf("membership changed: %#v %v", renamed, err)
	}
	member, err := a.repo.GetPackModInPack(ctx, packID, "folder-member")
	if err != nil || member.Category != key || member.FileName != "member.jar" {
		t.Fatalf("dependency changed: %#v %v", member, err)
	}
	if err := a.DeleteEmptyWorkbenchFolder(ctx, packID, child.ID, "nonempty"); !IsConflict(err) {
		t.Fatal("member folder deleted", err)
	}
	if err := a.DeleteEmptyWorkbenchFolder(ctx, packID, root.ID, "nonempty"); !IsConflict(err) {
		t.Fatal("parent deleted", err)
	}
	missing := "wdir-not-in-this-pack"
	if _, err := a.UpdatePackMod(ctx, packID, "folder-member", UpdateModInput{Category: &missing}, "missing"); !IsNotFound(err) {
		t.Fatal("unknown directory key accepted", err)
	}
	empty := ""
	if _, err := a.UpdatePackMod(ctx, packID, "folder-member", UpdateModInput{Category: &empty}, "out"); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteEmptyWorkbenchFolder(ctx, packID, child.ID, "delete"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RenameWorkbenchFolder(ctx, other.ID, root.ID, "steal", "cross"); !IsNotFound(err) {
		t.Fatal("cross-pack rename", err)
	}
}

func TestWorkbenchFoldersValidationDepthAndAtomicEvidence(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	for _, name := range []string{"", " ", "..", ".", "a/b", `a\b`, "bad\nname", strings.Repeat("长", 129)} {
		if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: name}, "invalid"); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "unknown", Name: "x"}, "invalid"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal(err)
	}
	if _, err := a.CreateWorkbenchFolder(ctx, "absent", CreateWorkbenchFolderInput{Area: "items", Name: "x"}, "missing"); !IsNotFound(err) {
		t.Fatal(err)
	}
	var parent *string
	for i := 0; i < 16; i++ {
		folder, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "content", ParentID: parent, Name: "目录"}, "depth")
		if err != nil {
			t.Fatalf("depth %d: %v", i+1, err)
		}
		id := folder.ID
		parent = &id
	}
	if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "content", ParentID: parent, Name: "太深"}, "depth"); !errors.Is(err, ErrInvalidArgument) {
		t.Fatal("depth not bounded", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER refuse_folder_evidence BEFORE INSERT ON outbox_events WHEN new.event_type='folder.created' BEGIN SELECT RAISE(ABORT,'fixture rollback'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "assets", Name: "回滚"}, "rollback"); err == nil {
		t.Fatal("outbox failure ignored")
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM workbench_folders WHERE pack_id=? AND area='assets'`, packID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial folder: %d %v", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_events WHERE request_id='rollback'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial audit: %d %v", count, err)
	}
	if _, err := db.Exec(`DROP TRIGGER refuse_folder_evidence`); err != nil {
		t.Fatal(err)
	}
	for _, area := range []string{"project", "game", "mods", "items", "recipes", "assets", "quest"} {
		if _, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: area, Name: "空目录"}, "area"); err != nil {
			t.Fatalf("%s: %v", area, err)
		}
	}
	// Parent cascades must not make normal pack deletion fail.
	if _, err := db.Exec(`DELETE FROM packs WHERE id=?`, packID); err != nil {
		t.Fatal("pack folder cascade", err)
	}
}

func TestWorkbenchFolderOrganizationKeepsCatalogRevisions(t *testing.T) {
	a, db, packID := p6Fixture(t)
	ctx := context.Background()
	read := func() (int64, int64) {
		t.Helper()
		var config, source int64
		if err := db.QueryRow(`SELECT config_revision,COALESCE((SELECT source_revision FROM pack_catalog_state WHERE pack_id=packs.id),0) FROM packs WHERE id=?`, packID).Scan(&config, &source); err != nil {
			t.Fatal(err)
		}
		return config, source
	}
	config, source := read()
	root, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", Name: "科技"}, "root")
	if err != nil {
		t.Fatal(err)
	}
	child, err := a.CreateWorkbenchFolder(ctx, packID, CreateWorkbenchFolderInput{Area: "mods", ParentID: &root.ID, Name: "子目录"}, "child")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.RenameWorkbenchFolder(ctx, packID, root.ID, "工业", "rename"); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteEmptyWorkbenchFolder(ctx, packID, child.ID, "delete"); err != nil {
		t.Fatal(err)
	}
	newConfig, newSource := read()
	if config != newConfig || source != newSource {
		t.Fatalf("organization invalidated catalog: %d/%d -> %d/%d", config, source, newConfig, newSource)
	}
}
