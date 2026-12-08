package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestDeliveryBlocksCorruptAppliedRecipeOreAndQuest(t *testing.T) {
	ctx := context.Background()
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	if err := app.RegisterExportDirectory(ctx, "corrupt-revisions", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ kind, payload string }{
		{"recipe", `{"schema_version":1,"type":"shaped","input":null,"output":null}`},
		{"ore", `{"schema_version":1,"dimension":"minecraft:overworld","block":"minecraft:ore","min_y":"-12","max_y":64}`},
	} {
		doc, rev, err := app.CreateContent(ctx, packID, CreateContentInput{
			Kind: item.kind, Slug: item.kind, Title: item.kind, Payload: json.RawMessage(item.payload),
		}, "test-draft")
		if err != nil {
			t.Fatal(err)
		}
		validation, err := app.ValidateContent(ctx, packID, doc.ID, rev.ID, "test-validation")
		if err != nil || validation.Status != "failed" {
			t.Fatalf("invalid %s returned %+v, %v", item.kind, validation, err)
		}
		if _, err := app.ApplyContent(ctx, packID, doc.ID, rev.ID, "test-apply"); err == nil {
			t.Fatalf("invalid %s was applied", item.kind)
		}
		// Model applied records from a binary that trusted field presence only.
		mustExec(t, db, `UPDATE content_revisions SET state='applied' WHERE id=?`, rev.ID)
		mustExec(t, db, `UPDATE content_documents SET active_revision_id=? WHERE id=?`, rev.ID, doc.ID)
	}
	validQuest := QuestDraft{
		Chapters: []QuestChapter{{ID: "root", Title: "Root"}},
		Nodes:    []QuestNode{{ID: "node-a", ChapterID: "root", Title: "A"}},
	}
	if _, _, err := app.SaveQuestDraft(ctx, packID, validQuest, 0, "quest-draft"); err != nil {
		t.Fatal(err)
	}
	quest, err := app.ApplyQuest(ctx, packID, "quest-apply")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE quest_nodes SET rewards='{"kind":"bad-legacy-shape"}' WHERE revision_id=?`, quest.RevisionID)
	checks, err := app.RunDeliveryChecks(ctx, packID, versionID, []DeliveryCheck{
		{Kind: "content", Status: "passed"}, {Kind: "quest", Status: "passed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	blocked := make(map[string]bool)
	for _, row := range checks {
		blocked[row.Kind] = row.Status == "blocked"
	}
	if !blocked["content"] || !blocked["quest"] {
		t.Fatalf("old invalid applied revisions were accepted: %+v", checks)
	}
	if _, err := app.BuildPack(ctx, BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "corrupt-revisions"}); !errors.Is(err, ErrDeliveryBlocked) {
		t.Fatalf("build = %v, expected blocked delivery", err)
	}
}

func TestDeliveryRefusesLiveMembershipThatDriftedFromVersionLock(t *testing.T) {
	ctx := context.Background()
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	members, err := app.repo.ListPackMembers(ctx, packID)
	if err != nil {
		t.Fatal(err)
	}
	mods := make([]Mod, 0, len(members))
	for _, m := range members {
		mods = append(mods, modDTO(m))
	}
	lock, err := json.Marshal(map[string]any{"schemaVersion": 2, "packId": packID, "mods": mods})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `INSERT INTO pack_locks(id,pack_id,snapshot_schema_version,snapshot_json,snapshot_sha256,created_at) VALUES('pinned',?,2,?,?,10)`, packID, string(lock), hashJSON(lock))
	mustExec(t, db, `UPDATE pack_versions SET lock_id='pinned' WHERE id=?`, versionID)
	checks, err := app.RunDeliveryChecks(ctx, packID, versionID, nil)
	if err != nil || len(checks) != 6 {
		t.Fatalf("checks = %+v, %v", checks, err)
	}
	for _, row := range checks {
		if row.Status == "blocked" {
			t.Fatalf("matching lock blocked: %+v", row)
		}
	}
	mustExec(t, db, `UPDATE pack_mods SET required=NOT required WHERE pack_id=? AND origin <> 'builtin'`, packID)
	stale, err := app.ListDeliveryChecks(ctx, packID, versionID)
	if err != nil || len(stale) != 6 || stale[0].Status != "stale" {
		t.Fatalf("lock drift checks = %+v, %v", stale, err)
	}
	if err := app.RegisterExportDirectory(ctx, "lock-drift", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	_, err = app.BuildPack(ctx, BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "lock-drift"})
	var domain *DomainError
	if !errors.As(err, &domain) || domain.Code != "build_lock_mismatch" {
		t.Fatalf("build from changed members = %v", err)
	}
}
