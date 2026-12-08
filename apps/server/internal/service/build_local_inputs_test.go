package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildLocalModUsesBoundSelectionAndRejectsSameNameReplacements(t *testing.T) {
	for _, scenario := range []struct{ name, path string }{
		{"legacy-indexed", ""},
		{"selected-basename", "collision.jar"},
		{"selected-relative", "mods/collision.jar"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			db, app, packID, versionID := newP7Fixture(t)
			defer db.Close()
			root := t.TempDir()
			for _, sub := range []string{"mods", "resourcepacks"} {
				if err := os.Mkdir(filepath.Join(root, sub), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := app.repo.SetPackInstanceDir(ctx, packID, root); err != nil {
				t.Fatal(err)
			}
			body := buildMinimalJar(t)
			path := filepath.Join(root, "mods", "collision.jar")
			other := filepath.Join(root, "resourcepacks", "collision.jar")
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other, body, 0600); err != nil {
				t.Fatal(err)
			}
			sha1, sha256, sha512 := measuredArchive(body)
			mod, err := app.AddLocalPackMod(ctx, packID, LocalModInput{
				DisplayName: "Collision", FileName: "collision.jar", SHA1: sha1, SHA256: sha256, Size: int64(len(body)), Required: true,
			}, "test")
			if err != nil {
				t.Fatal(err)
			}
			if scenario.path != "" {
				member, err := app.repo.GetPackModInPack(ctx, packID, mod.ID)
				if err != nil {
					t.Fatal(err)
				}
				member.ModID = "local_collision"
				selection := verifiedPackSelection(member, "1.0", sha256, sha512, "", int64(len(body)), app.nowMillis())
				selection.LogicalPath = scenario.path
				if err := app.repo.EnsurePackSelection(ctx, selection); err != nil {
					t.Fatal(err)
				}
			}
			pack, _ := app.repo.GetPack(ctx, packID)
			version, _ := app.repo.GetPackVersion(ctx, packID, versionID)
			sources, err := app.repo.ListPackAssemblySources(ctx, packID)
			if err != nil || len(sources) != 1 || (scenario.path != "" && (sources[0].LocalFileID == "" || sources[0].LogicalPath != scenario.path)) {
				t.Fatalf("sources = %+v, %v", sources, err)
			}
			files, err := app.assembleFromPackAuthority(ctx, pack, version)
			if err != nil || len(files) != 2 || files[1].Path != "overrides/mods/collision.jar" || !bytes.Equal(files[1].Content, body) {
				t.Fatalf("assembly = %d entries, %v", len(files), err)
			}
			if err := os.WriteFile(path, bytes.Repeat([]byte{42}, len(body)), 0600); err != nil {
				t.Fatal(err)
			}
			assertRejected := func() {
				t.Helper()
				_, err := app.assembleFromPackAuthority(ctx, pack, version)
				var domain *DomainError
				if !errors.As(err, &domain) || domain.Code != "build_mod_source_unresolved" {
					t.Fatalf("unsafe fallback accepted: %v", err)
				}
			}
			assertRejected()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			assertRejected()
			if scenario.path == "mods/collision.jar" {
				if err := os.WriteFile(path, body, 0600); err != nil {
					t.Fatal(err)
				}
				mustExec(t, db, `INSERT INTO version_files(version_id,role,logical_path,file_id,required)
					SELECT version_id,role,'mods/nested/collision.jar',file_id,required FROM version_files
					WHERE logical_path='mods/collision.jar' AND role='primary'`)
				assertRejected()
			}
		})
	}
}
