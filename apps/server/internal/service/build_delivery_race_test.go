package service

import (
	"context"
	"errors"
	"testing"

	"mpackstation/internal/store"
)

func TestBuildRechecksDeliveryOnAdmissionRegistrationAndReuse(t *testing.T) {
	for _, stage := range []string{"admission", "registration", "reuse"} {
		t.Run(stage, func(t *testing.T) {
			db, app, pack, version := newP7Fixture(t)
			defer db.Close()
			seedPack(t, db, pack, false)
			ctx := t.Context()
			if err := app.RegisterExportDirectory(ctx, "build", t.TempDir()); err != nil {
				t.Fatal(err)
			}
			in := BuildInput{PackID: pack, PackVersionID: version, ExportDirName: "build", Checks: []DeliveryCheck{{Kind: "conflict", Status: "passed"}}}
			if stage == "reuse" {
				if _, err := app.BuildPack(ctx, in); err != nil {
					t.Fatal(err)
				}
				mustExec(t, db, "DELETE FROM pack_run_artifacts WHERE pack_id=?", pack)
			}
			// A second invocation records a block after the initial read, just
			// before this build gets its writer. No sleeps or concurrent I/O.
			build := *app
			calls := 0
			blockAt := 1
			if stage == "registration" {
				blockAt = 2
			}
			build.commitFn = func(ctx context.Context, fn func(context.Context, *store.Repository) error) error {
				calls++
				if calls == blockAt {
					if _, err := app.RunDeliveryChecks(ctx, pack, version, []DeliveryCheck{{Kind: "conflict", Status: "blocked"}}); err != nil {
						return err
					}
				}
				return app.commitRepo(ctx, fn)
			}
			if _, err := build.BuildPack(ctx, in); !errors.Is(err, ErrDeliveryBlocked) || calls != blockAt {
				t.Fatalf("calls=%d build error=%v", calls, err)
			}
			projectIndexCount(t, db, "SELECT COUNT(*) FROM pack_run_artifacts", 0)
			projectIndexCount(t, db, "SELECT COUNT(*) FROM delivery_checks WHERE status='blocked' AND kind='conflict'", 1)
			if stage != "reuse" {
				projectIndexCount(t, db, "SELECT COUNT(*) FROM artifacts", 0)
			}
			if _, err := app.RunDeliveryChecks(ctx, pack, version, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := app.BuildPack(ctx, in); err != nil {
				t.Fatal("retry after new checks", err)
			}
			projectIndexCount(t, db, "SELECT COUNT(*) FROM artifacts", 1)
			projectIndexCount(t, db, "SELECT COUNT(*) FROM pack_run_artifacts", 1)
		})
	}
}
