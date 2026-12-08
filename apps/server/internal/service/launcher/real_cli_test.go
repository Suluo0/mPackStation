package launcher_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/service/launcher"
)

func TestRealRustLauncherFixture(t *testing.T) {
	bin := os.Getenv("MPACK_TEST_LAUNCHER_BIN")
	if bin == "" {
		t.Skip("set MPACK_TEST_LAUNCHER_BIN to the built launcher for this cross-language fixture")
	}
	runner := &launcher.Runner{BinPath: bin, Available: true}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	data, err := runner.InstallFromMrpack(ctx, filepath.Join(dir, "absent.mrpack"), dir, "", "", nil)
	if len(data) != 0 || err == nil || !strings.Contains(err.Error(), "Io:") {
		t.Fatalf("missing source produced data=%s err=%v", data, err)
	}

	const version = "fixture-snapshot"
	profile := filepath.Join(dir, "versions", version)
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, contents string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(contents), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(profile, version+".json"), `{"id":"fixture-snapshot","type":"snapshot","mainClass":"FixtureMain",
        "assets":"fixture","assetIndex":{"id":"fixture","sha1":"0000000000000000000000000000000000000000",
        "size":0,"totalSize":0,"url":"https://example.invalid/unused"},"libraries":[],
        "arguments":{"game":[],"jvm":[]},"javaVersion":{"component":"fixture-runtime","majorVersion":21}}`)
	write(filepath.Join(profile, version+".jar"), "fixture never opened")
	for _, major := range []int{17, 21} {
		extension := "sh"
		script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -version ]; then\n  echo 'openjdk version \"%d.0.1\"' >&2\n  exit 0\nfi\necho fixture-launched\nexit 7\n", major)
		if runtime.GOOS == "windows" {
			extension = "cmd"
			script = fmt.Sprintf("@echo off\r\nif \"%%~1\"==\"-version\" (\r\n  >&2 echo openjdk version \"%d.0.1\"\r\n  exit /b 0\r\n)\r\necho fixture-launched\r\nexit /b 7\r\n", major)
		}
		java := filepath.Join(dir, fmt.Sprintf("java-%d.%s", major, extension))
		write(java, script)
		logs := make(chan string, 4)
		exited := make(chan int, 1)
		lost := make(chan error, 1)
		identity := filepath.Join(dir, "fixture-identity")
		start, err := runner.LaunchManaged(ctx, launcher.LaunchSpec{
			Version: version, MinecraftDir: dir, Username: "FixturePlayer", JavaPath: java, IdentityFile: identity,
		}, launcher.ManagedHandlers{
			OnLog:  func(_, line string) { logs <- line },
			OnExit: func(code int) { exited <- code },
			OnLost: func(_ int, err error) { lost <- err },
		})
		if major == 17 {
			var rejected *launcher.LaunchRejected
			if !errors.As(err, &rejected) || !strings.Contains(err.Error(), "JavaVersionIncompatible") || start.PID != 0 {
				t.Fatalf("Java 17 start=%+v, err=%v", start, err)
			}
			continue
		}
		if err != nil || start.PID <= 0 || !start.Managed {
			t.Fatalf("Java 21 start=%+v, err=%v", start, err)
		}
		select {
		case code := <-exited:
			if code != 7 {
				t.Fatalf("exit code = %d", code)
			}
			proof, err := os.ReadFile(identity + ".exit")
			if err != nil || string(proof) != "7" {
				t.Fatalf("persisted exit proof = %q, err = %v", proof, err)
			}
		case err := <-lost:
			t.Fatalf("observer lost: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		select {
		case line := <-logs:
			if line != "fixture-launched" {
				t.Fatalf("log = %q", line)
			}
		default:
			t.Fatal("managed fixture produced no log")
		}
	}
}
