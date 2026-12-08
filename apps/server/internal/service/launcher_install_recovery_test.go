package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"mpackstation/internal/task"
)

func TestRecoverInterruptedInstallReusesExactSource(t *testing.T) {
	ctx := context.Background()
	t.Setenv("MPACK_LAUNCHER_BIN", os.Args[0])
	var dir string
	calls := 0
	runner := &admissionRunner{install: func() (json.RawMessage, error) {
		calls++
		partial := filepath.Join(dir, "download.fixture")
		if calls == 1 {
			if err := os.WriteFile(partial, []byte("partial"), 0o600); err != nil {
				t.Fatal(err)
			}
			return nil, errors.New("interrupted")
		}
		if data, err := os.ReadFile(partial); err != nil || string(data) != "partial" {
			t.Fatalf("recovery did not use original directory: %q %v", data, err)
		}
		if err := os.WriteFile(partial, []byte("verified"), 0o600); err != nil {
			t.Fatal(err)
		}
		return json.RawMessage(`{"version_id":"verified-1.20.1"}`), nil
	}}
	a, q, first, _ := admissionFixture(t, task.KindLauncherInstall, runner)
	a.SetTaskQueue(q)
	var input LauncherInstallPayload
	if err := json.Unmarshal(first.Payload, &input); err != nil {
		t.Fatal(err)
	}
	dir = input.MinecraftDir
	if _, err := q.RunOnce(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if list, err := a.ListLauncherInstalls(ctx, "pack-a", dir); err != nil || len(list) != 0 {
		t.Fatalf("partial installation became visible: %+v %v", list, err)
	}
	if _, _, err := a.SubmitLauncherInstall(ctx, input); err == nil {
		t.Fatal("ordinary install bypassed unresolved admission")
	}
	if _, _, err := a.SubmitLauncherLaunch(ctx, LauncherLaunchPayload{PackID: input.PackID, MinecraftDir: dir, Version: "1.20.1", Username: "fixture"}); err == nil {
		t.Fatal("partial installation allowed a game launch")
	}
	if err := checkPendingInstall(ctx, a.repo, dir, input.PackID, first.ID, "changed"); err == nil {
		t.Fatal("recovery permitted foreign input")
	}
	recovery, err := a.RecoverLauncherInstall(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := a.RecoverLauncherInstall(ctx, first.ID)
	if err != nil || repeat.ID != recovery.ID || recovery.ID == first.ID {
		t.Fatalf("repeat recovery = %+v, first recovery = %+v, err = %v", repeat, recovery, err)
	}
	if _, err := q.RunOnce(ctx, "recovery"); err != nil {
		t.Fatal(err)
	}
	list, err := a.ListLauncherInstalls(ctx, "pack-a", dir)
	if err != nil || len(list) != 1 || list[0].VersionID != "verified-1.20.1" || calls != 2 {
		t.Fatalf("conflicting install result: %+v, calls=%d, %v", list, calls, err)
	}
	if pending, err := a.repo.ListPendingLauncherInstalls(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("verified install did not clear prior intent: %+v %v", pending, err)
	}
}
