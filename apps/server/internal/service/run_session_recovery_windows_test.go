//go:build windows

package service

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"mpackstation/internal/service/launcher"
	"mpackstation/internal/store"
)

func TestOwnedGameLifecycleHelper(t *testing.T) {
	if os.Getenv("MPACK_TEST_OWNED_GAME") == "1" {
		// The test owns this helper and always reaps it after exercising recovery.
		for {
			time.Sleep(time.Second)
		}
	}
}

func TestRecoverAndStopOwnedWindowsProcess(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "restart.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestOwnedGameLifecycleHelper$")
	cmd.Env = append(os.Environ(), "MPACK_TEST_OWNED_GAME=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(process)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	identity := launcher.GameIdentity{PID: cmd.Process.Pid, Created: uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)}
	first := New(db)
	session, err := first.StartRunSession(ctx, "", t.TempDir(), "1.21.1")
	if err != nil {
		t.Fatal(err)
	}
	first.RunSessions().note(session.ID, "game played before server restart")
	// No started update reached the DB before the previous Go process exited.
	// The new service instance starts with an empty in-memory hub.
	second := New(db)
	proofPath := second.RunSessions().identityPath(session.ID)
	writeProof := func(proof launcher.GameIdentity) {
		t.Helper()
		bytes, _ := json.Marshal(proof)
		if err := os.WriteFile(proofPath, bytes, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wrong := identity
	wrong.Created-- // Same numeric PID, another process.
	writeProof(wrong)
	stale, err := second.StopRunSession(ctx, session.ID)
	if err != nil || stale.Status != "exited" {
		t.Fatalf("PID reuse should leave the matching process absent: %+v %v", stale, err)
	}
	if alive, err := launcher.InspectGame(identity, false); err != nil || !alive {
		t.Fatalf("unrelated process was affected: live=%v err=%v", alive, err)
	}

	// Model a separate session and valid proof for the process.
	next, err := first.StartRunSession(ctx, "", session.MinecraftDir, "1.21.1")
	if err != nil {
		t.Fatal(err)
	}
	proofPath = second.RunSessions().identityPath(next.ID)
	writeProof(identity)
	claimed, err := second.GetRunSession(ctx, next.ID)
	if err != nil || claimed.Status != "running" || claimed.PID != identity.PID || claimed.Observing || !claimed.CanStop {
		t.Fatalf("recovered session = %+v, %v", claimed, err)
	}
	logs, err := second.RunSessionLines(ctx, session.ID, 0, 25)
	if err != nil || len(logs) != 1 {
		t.Fatalf("history did not survive restart: %+v, %v", logs, err)
	}
	if _, err := second.StopRunSession(ctx, next.ID); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	closed, err := second.GetRunSession(ctx, next.ID)
	if err != nil || closed.Status != "exited" || closed.CanStop || closed.ExitCode != nil {
		t.Fatalf("recovered exit = %+v, %v", closed, err)
	}
}
