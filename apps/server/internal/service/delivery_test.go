package service

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestDeliveryCheckInvalidatesOnAppliedRecipeAndDependencyChange(t *testing.T) {
	ctx := context.Background()
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	if err := app.RegisterExportDirectory(ctx, "delivery", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	mustExec(t, db, `INSERT INTO content_documents(id,pack_id,kind,slug,title,active_revision_id,created_at,updated_at)
		VALUES('recipe-doc',?,'recipe','recipe','Recipe','recipe-v1',?,?)`, packID, now, now)
	mustExec(t, db, `INSERT INTO content_revisions(id,document_id,revision,state,payload,created_at)
		VALUES('recipe-v1','recipe-doc',1,'applied','{"schema_version":1,"type":"shapeless","input":[{"item":"minecraft:stone"}],"output":{"item":"minecraft:gravel","count":1}}',?)`, now)

	checks, err := app.RunDeliveryChecks(ctx, packID, versionID, nil)
	if err != nil || len(checks) != 6 {
		t.Fatalf("delivery check = %+v, %v", checks, err)
	}
	in := BuildInput{PackID: packID, PackVersionID: versionID, ExportDirName: "delivery"}
	first, err := app.BuildPack(ctx, in)
	if err != nil || first.SourceFingerprint != checks[0].InputFingerprint {
		t.Fatalf("build = %+v, %v, check fingerprint %s", first, err, checks[0].InputFingerprint)
	}
	current, err := app.ListDeliveryChecks(ctx, packID, versionID)
	if err != nil || !reflect.DeepEqual(current, checks) {
		t.Fatalf("reloaded checks = %+v, %v, want %+v", current, err, checks)
	}
	manifest, err := NewP7Service(db).ArtifactInputs(ctx, packID, first.Artifact.ID)
	if err != nil || hashJSON(manifest) != first.SourceFingerprint {
		t.Fatalf("artifact manifest = %s, %v", manifest, err)
	}
	var provenance struct {
		Files []struct{ Path, SHA256 string } `json:"files"`
	}
	if err := json.Unmarshal(manifest, &provenance); err != nil || len(provenance.Files) != 1 ||
		provenance.Files[0].Path != mrpackManifestPath || len(provenance.Files[0].SHA256) != 64 {
		t.Fatalf("artifact manifest files = %+v, %v", provenance, err)
	}

	mustExec(t, db, `UPDATE content_revisions SET state='archived' WHERE id='recipe-v1'`)
	mustExec(t, db, `INSERT INTO content_revisions(id,document_id,revision,state,payload,created_at)
		VALUES('recipe-v2','recipe-doc',2,'applied','{"schema_version":1,"type":"shapeless","input":[{"item":"minecraft:stone"}],"output":{"item":"minecraft:gravel","count":2}}',?)`, now)
	mustExec(t, db, `UPDATE content_documents SET active_revision_id='recipe-v2' WHERE id='recipe-doc'`)
	assertStale := func() {
		t.Helper()
		rows, err := app.ListDeliveryChecks(ctx, packID, versionID)
		if err != nil || len(rows) != 6 {
			t.Fatalf("stale checks missing: %+v, %v", rows, err)
		}
		for _, row := range rows {
			if row.Status != "stale" {
				t.Fatalf("old result still effective: %+v", row)
			}
		}
	}
	assertStale()
	second, err := app.BuildPack(ctx, in)
	if err != nil || second.SourceFingerprint == first.SourceFingerprint {
		t.Fatalf("recipe build = %+v, %v, prior %+v", second, err, first)
	}
	mustExec(t, db, `INSERT INTO mod_dependencies(id,pack_id,from_pack_mod_id,to_project_id,type,created_at)
		SELECT 'dependency-new', pack_id, id, 'new-project', 'optional', ? FROM pack_mods
		WHERE pack_id=? AND origin<>'builtin' ORDER BY id LIMIT 1`, now, packID)
	assertStale()
	third, err := app.BuildPack(ctx, in)
	if err != nil || third.SourceFingerprint == second.SourceFingerprint {
		t.Fatalf("dependency build = %+v, %v, prior %+v", third, err, second)
	}
	if err := os.Remove(third.Artifact.Path); err != nil {
		t.Fatal(err)
	}
	repeat, err := app.BuildPack(ctx, in)
	if err != nil || repeat.Artifact.ID != third.Artifact.ID || repeat.Artifact.SHA256 != third.Artifact.SHA256 {
		t.Fatalf("same-input repeat = %+v, %v", repeat, err)
	}
}

func TestCallerCannotMarkAnActualConflictPassed(t *testing.T) {
	ctx := context.Background()
	db, app, packID, versionID := newP7Fixture(t)
	defer db.Close()
	seedPack(t, db, packID, false)
	seedPendingConflict(t, db, packID, "required", "error", "pending", "Missing required dependency")
	checks, err := app.RunDeliveryChecks(ctx, packID, versionID, []DeliveryCheck{{Kind: "conflict", Status: "passed"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range checks {
		if check.Kind == "conflict" && check.Status == "blocked" {
			return
		}
	}
	t.Fatalf("expected actual block, got %+v", checks)
}
