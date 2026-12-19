package service

import (
	"context"
	"errors"
	"testing"

	"mpackstation/internal/store"
	"mpackstation/internal/store/storetest"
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
				storetest.ClearRunTarget(t, db, pack)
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
			storetest.RequireCount(t, db, storetest.RunTargets, 0)
			storetest.RequireCount(t, db, storetest.BlockedConflicts, 1)
			if stage != "reuse" {
				storetest.RequireCount(t, db, storetest.BuildArtifacts, 0)
			}
			if _, err := app.RunDeliveryChecks(ctx, pack, version, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := app.BuildPack(ctx, in); err != nil {
				t.Fatal("retry after new checks", err)
			}
			storetest.RequireCount(t, db, storetest.BuildArtifacts, 1)
			storetest.RequireCount(t, db, storetest.RunTargets, 1)
		})
	}
}
