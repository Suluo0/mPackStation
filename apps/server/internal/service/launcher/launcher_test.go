// Package launcher_test — the Go side of the launcher process boundary.
//
// Why this file exists: mpack-launcher is a Rust binary and this machine has no
// cargo, so the only way to prove the exec plumbing and the JSON Lines protocol
// parser is to run a fake launcher script that speaks the same protocol. These
// tests cover the parser contract (phase/result/non-JSON/exit code), not the
// Rust implementation — that remains verified only against the protocol stub.
package launcher_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"mpackstation/internal/service/launcher"
)

func init() {
	switch os.Getenv("MPACK_LAUNCHER_TEST_HELPER") {
	case "install-fast-result":
		fmt.Println(`{"type":"result","success":true,"data":{"version_id":"fixture"}}`)
		os.Exit(0)
	case "install-stderr-flood":
		fmt.Fprint(os.Stderr, "discarded-header"+strings.Repeat("x", 1024*1024)+"retained-tail")
		os.Exit(23)
	case "install-oversized-line":
		fmt.Println(strings.Repeat("x", 2*1024*1024))
		time.Sleep(2 * time.Second)
		_ = os.WriteFile(os.Getenv("MPACK_LAUNCHER_HELPER_DONE_FILE"), []byte("escaped"), 0o600)
		os.Exit(0)
	case "install-closed-stdout":
		fmt.Println(`{"type":"phase","phase":"installing","message":"fixture closes stdout"}`)
		_ = os.Stdout.Close()
		time.Sleep(2 * time.Second)
		_ = os.WriteFile(os.Getenv("MPACK_LAUNCHER_HELPER_DONE_FILE"), []byte("escaped"), 0o600)
		os.Exit(0)
	case "blocked":
		for {
			time.Sleep(time.Second)
		}
	case "phase-then-started":
		fmt.Println(`{"type":"phase","phase":"launching","message":"before handoff"}`)
		fmt.Println(`{"type":"result","success":true,"data":{"pid":4242,"managed":true}}`)
		for {
			time.Sleep(time.Second)
		}
	case "started":
		fmt.Println(`{"type":"result","success":true,"data":{"pid":4242,"managed":true}}`)
		time.Sleep(80 * time.Millisecond)
		fmt.Println(`{"type":"log","stream":"stdout","line":"still alive"}`)
		fmt.Println(`{"type":"exit","code":0}`)
		os.Exit(0)
	case "lost":
		fmt.Println(`{"type":"result","success":true,"data":{"pid":4343,"managed":true}}`)
		os.Exit(0)
	case "ai-debug":
		if !strings.Contains(" "+strings.Join(os.Args[1:], " ")+" ", " --ai-debug ") ||
			!strings.Contains(" "+strings.Join(os.Args[1:], " ")+" ", " --wait ") {
			os.Exit(33)
		}
		fmt.Println(`{"type":"result","success":true,"data":{"pid":4242,"managed":true,"debugSessionId":"12345678-1234-1234-1234-123456789abc"}}`)
		fmt.Println(`{"type":"exit","code":0}`)
		os.Exit(0)
	case "invalid-started":
		fmt.Println(`{"type":"result","success":true,"data":{"managed":true}}`)
		os.Exit(0)
	case "tree-root":
		child := exec.Command(os.Args[0], "-test.run=^TestLauncherWindowsTreeChildHelper$")
		child.Env = append(os.Environ(), "MPACK_LAUNCHER_TEST_HELPER=tree-child")
		if err := child.Start(); err != nil {
			os.Exit(31)
		}
		// Publish the marker atomically: the parent polls the file and used to
		// observe the zero-byte file created by a non-atomic write, which made
		// this Windows job assignment test fail intermittently.
		if err := writePIDMarker(os.Getenv("MPACK_CHILD_PID_FILE"), child.Process.Pid); err != nil {
			os.Exit(32)
		}
		for {
			time.Sleep(time.Second)
		}
	case "tree-child":
		for {
			time.Sleep(time.Second)
		}
	case "started-close-stdout":
		fmt.Println(`{"type":"result","success":true,"data":{"pid":4455,"managed":true}}`)
		_ = os.WriteFile(os.Getenv("MPACK_LAUNCHER_HELPER_PID_FILE"), []byte(strconv.Itoa(os.Getpid())), 0o600)
		_ = os.Stdout.Close()
		for {
			if _, err := os.Stat(os.Getenv("MPACK_LAUNCHER_HELPER_RELEASE_FILE")); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_ = os.WriteFile(os.Getenv("MPACK_LAUNCHER_HELPER_DONE_FILE"), []byte("done"), 0o600)
		os.Exit(0)
	}
}

// writePIDMarker publishes a PID through temp-write + rename so a concurrent
// reader never observes a partially written file.
func writePIDMarker(path string, pid int) error {
	temp := path + ".tmp"
	if err := os.WriteFile(temp, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

const scriptTmpl = `#!/bin/sh
%s
`

// fakeLauncher writes an executable /bin/sh script that emits the given lines,
// in order, to stdout, then exits with code. stderr lines go to stderr.
func fakeLauncher(t *testing.T, stdout []string, stderr []string, code int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	var b strings.Builder
	for _, l := range stderr {
		b.WriteString("printf '%s\\n' " + shQuote(l) + " >&2\n")
	}
	for _, l := range stdout {
		b.WriteString("printf '%s\\n' " + shQuote(l) + "\n")
	}
	if code != 0 {
		b.WriteString("exit " + strconv.Itoa(code) + "\n")
	}
	path := filepath.Join(t.TempDir(), "mpack-launcher")
	if err := os.WriteFile(path, []byte(scriptTmpl+b.String()), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	return path
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func phaseLine(phase, message string) string {
	return `{"type":"phase","phase":"` + phase + `","message":"` + message + `"}`
}

func resultLine(data string) string {
	return `{"type":"result","success":true,"data":` + data + `}`
}

// TestInstall_StreamsPhasesThenResult: phases arrive in emission order and the
// result payload is returned verbatim.
func TestInstall_StreamsPhasesThenResult(t *testing.T) {
	launcherBin := fakeLauncher(t, []string{
		"not json at all — must be skipped",
		"",
		phaseLine("preparing", "准备版本目录"),
		resultLine(`{"version":"1.20.1","files":42}`),
	}, nil, 0)
	r := &launcher.Runner{BinPath: launcherBin, Available: true}

	var got [][2]string
	data, err := r.Install(context.Background(), "1.20.1", t.TempDir(), "fabric", "", "", "",
		func(phase, message string) { got = append(got, [2]string{phase, message}) })
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(got) != 1 || got[0][0] != "preparing" || got[0][1] != "准备版本目录" {
		t.Fatalf("phases = %v, want one preparing event", got)
	}
	var out struct {
		Version string `json:"version"`
		Files   int    `json:"files"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("result data %s: %v", data, err)
	}
	if out.Version != "1.20.1" || out.Files != 42 {
		t.Fatalf("result = %+v, want version=1.20.1 files=42", out)
	}
}

// TestInstall_FailureResultWinsOverExitCode: a success=false result must surface
// as an error even when the process exits 0 — otherwise a failed install would
// be reported to the UI as done.
func TestInstall_FailureResultWinsOverExitCode(t *testing.T) {
	bin := fakeLauncher(t, []string{
		phaseLine("downloading_assets", "开始下载"),
		`{"type":"result","success":false,"error":"version_not_found","message":"没有 1.99.0"}`,
	}, nil, 0)
	r := &launcher.Runner{BinPath: bin, Available: true}

	_, err := r.Install(context.Background(), "1.99.0", t.TempDir(), "", "", "", "", nil)
	if err == nil {
		t.Fatal("want error for success=false result, got nil")
	}
	if !strings.Contains(err.Error(), "version_not_found") || !strings.Contains(err.Error(), "没有 1.99.0") {
		t.Fatalf("err = %v, want it to carry the launcher error code and message", err)
	}
}

// TestRun_NonZeroExitWithoutResult: a crash must report the exit code plus
// stderr, so the task log has something actionable.
func TestRun_NonZeroExitWithoutResult(t *testing.T) {
	bin := fakeLauncher(t, []string{phaseLine("launching", "启动中")},
		[]string{"panic: java not found"}, 2)
	r := &launcher.Runner{BinPath: bin, Available: true}

	_, err := r.Launch(context.Background(), launcher.LaunchSpec{
		Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player",
	}, nil)
	if err == nil {
		t.Fatal("want error when the binary exits non-zero without a result")
	}
	if !strings.Contains(err.Error(), "java not found") {
		t.Fatalf("err = %v, want stderr included", err)
	}
}

// TestInstall_ForwardsMcFlag: 回归护栏 —— Rust 侧 install 子命令的必填旗标是 --mc
// （launcherCore/src/cli.rs InstallArgs），并且根本没有 --version。
// 之前 Go 发的是 `install --version`，真实二进制会被 clap 直接拒掉（退出码 2），
// 而协议桩不校验旗标，所以链路测试当时全绿 —— 这个用例锁住 argv。
func TestInstall_ForwardsMcFlag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	joined := `printf '{"type":"result","success":true,"data":{"args":"%s"}}\n' "$*"`
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+joined+"\n"), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	r := &launcher.Runner{BinPath: bin, Available: true}

	data, err := r.Install(context.Background(), "1.20.1", "/tmp/mc", "fabric", "0.16.5", "bmclapi", "/opt/java/bin/java", nil)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	var out struct {
		Args string `json:"args"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("result data %s: %v", data, err)
	}
	for _, want := range []string{"install", "--mc", "1.20.1", "--dir", "/tmp/mc",
		"--loader", "fabric", "--loader-version", "0.16.5", "--mirror", "bmclapi",
		"--java", "/opt/java/bin/java"} {
		if !strings.Contains(out.Args, want) {
			t.Fatalf("argv = %q, missing %q", out.Args, want)
		}
	}
	if strings.Contains(out.Args, "--version") {
		t.Fatalf("argv = %q, install 不接受 --version（Rust 侧是 --mc）", out.Args)
	}
}

// TestLaunch_ForwardsArgs: the CLI flags the Rust binary expects must reach it,
// including the optional ones.
func TestLaunch_ForwardsArgs(t *testing.T) {
	// $@ goes into the result data, so the test can read back the argv.
	joined := `printf '{"type":"result","success":true,"data":{"args":"%s"}}\n' "$*"`
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+joined+"\n"), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	r := &launcher.Runner{BinPath: bin, Available: true}

	dir := t.TempDir()
	data, err := r.Launch(context.Background(), launcher.LaunchSpec{
		Version:      "1.20.1",
		MinecraftDir: dir,
		Username:     "Player",
		JavaPath:     "/usr/bin/java",
		XmxMB:        4096,
		XmsMB:        1024,
		JVMArgs:      []string{"-XX:+UseG1GC", "-XX:MaxGCPauseMillis=200"},
	}, nil)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	var out struct {
		Args string `json:"args"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("result data %s: %v", data, err)
	}
	// --xms / --jvm-args 是内核 cli.rs 早就声明、main.rs 却长期丢弃的两个旗标（G-014）；
	// 另外 --jvm-args 必须用等号形式 —— 值是 `-XX:` 开头的，分离形式要靠 clap 的
	// allow_hyphen_values 才能活下来。这里把形式和内容一起锁住。
	for _, want := range []string{"launch", "--version", "1.20.1", "--dir", dir,
		"--username", "Player", "--java", "/usr/bin/java", "--xmx", "4096",
		"--xms", "1024", "--jvm-args=-XX:+UseG1GC -XX:MaxGCPauseMillis=200"} {
		if !strings.Contains(out.Args, want) {
			t.Fatalf("argv = %q, missing %q", out.Args, want)
		}
	}
}

// TestLaunch_OptionalArgsOmitted: 缺省的内存/JVM 参数不能变成空旗标 ——
// 空的 --xmx "" 会让 clap 解析失败，整次启动挂在参数校验上。
func TestLaunch_OptionalArgsOmitted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	joined := `printf '{"type":"result","success":true,"data":{"args":"%s"}}\n' "$*"`
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+joined+"\n"), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	r := &launcher.Runner{BinPath: bin, Available: true}

	data, err := r.Launch(context.Background(), launcher.LaunchSpec{
		Version: "1.20.1", MinecraftDir: "/tmp/mc", Username: "Player",
	}, nil)
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	for _, unwanted := range []string{"--xmx", "--xms", "--jvm-args"} {
		if strings.Contains(string(data), unwanted) {
			t.Fatalf("argv = %s, want no %s when unset", data, unwanted)
		}
	}
}

func TestInstallHelperFastExitPreservesResult(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "install-fast-result")
	runner := &launcher.Runner{BinPath: os.Args[0], Available: true}
	for i := 0; i < 12; i++ {
		data, err := runner.Install(context.Background(), "fixture", t.TempDir(), "", "", "", "", nil)
		if err != nil || string(data) != `{"version_id":"fixture"}` {
			t.Fatalf("iteration %d: %s, %v", i, data, err)
		}
	}
}

func TestInstallHelperKeepsBoundedStderrTail(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "install-stderr-flood")
	runner := &launcher.Runner{BinPath: os.Args[0], Available: true}
	_, err := runner.Install(context.Background(), "fixture", t.TempDir(), "", "", "", "", nil)
	if err == nil || !strings.Contains(err.Error(), "exit status 23") ||
		!strings.Contains(err.Error(), "retained-tail") ||
		strings.Contains(err.Error(), "discarded-header") || len(err.Error()) > 17*1024 {
		t.Fatalf("expected bounded stderr tail and exit code, got an error of length %d", len(fmt.Sprint(err)))
	}
}

func TestInstallHelperReapsAfterOversizedOutputOrCancellation(t *testing.T) {
	for _, mode := range []string{"install-oversized-line", "install-closed-stdout"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("MPACK_LAUNCHER_TEST_HELPER", mode)
			marker := filepath.Join(t.TempDir(), "done")
			t.Setenv("MPACK_LAUNCHER_HELPER_DONE_FILE", marker)
			runner := &launcher.Runner{BinPath: os.Args[0], Available: true}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_, err := runner.Install(ctx, "fixture", t.TempDir(), "", "", "", "", nil)
			switch mode {
			case "install-oversized-line":
				if err == nil || !strings.Contains(err.Error(), "token too long") {
					t.Fatalf("expected output size rejection, got %v", err)
				}
			case "install-closed-stdout":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected cancellation after premature stdout EOF, got %v", err)
				}
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("fixture outlived the invocation: %v", err)
			}
		})
	}
}

func TestLaunchManaged_CancelBeforeStartedReapsProcessTree(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "blocked")
	r := &launcher.Runner{BinPath: os.Args[0], Available: true}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(75*time.Millisecond, cancel)
	started := time.Now()
	_, err := r.LaunchManaged(ctx, launcher.LaunchSpec{Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player"}, launcher.ManagedHandlers{})
	if err == nil {
		t.Fatal("canceled launch should fail before started")
	}
	if time.Since(started) > 4*time.Second {
		t.Fatalf("cancel took too long: %s", time.Since(started))
	}
}

func TestLaunchManaged_CanceledPhaseCannotHandOffBufferedStart(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "phase-then-started")
	runner := &launcher.Runner{BinPath: os.Args[0], Available: true}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start, err := runner.LaunchManaged(ctx, launcher.LaunchSpec{Version: "1.21.1"}, launcher.ManagedHandlers{
		OnPhase: func(_, _ string) { cancel() },
	})
	if err == nil || start.PID > 0 {
		t.Fatalf("canceled invocation accepted a later start: %+v, %v", start, err)
	}
}

func TestLaunchManaged_CancelAfterStartedKeepsSessionStream(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "started")
	r := &launcher.Runner{BinPath: os.Args[0], Available: true}
	ctx, cancel := context.WithCancel(context.Background())
	logs := make(chan string, 1)
	exits := make(chan int, 1)
	start, err := r.LaunchManaged(ctx, launcher.LaunchSpec{Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player"}, launcher.ManagedHandlers{
		OnLog:  func(_, line string) { logs <- line },
		OnExit: func(code int) { exits <- code },
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.PID != 4242 || !start.Managed {
		t.Fatalf("start = %+v", start)
	}
	cancel()
	select {
	case line := <-logs:
		if line != "still alive" {
			t.Fatalf("log = %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session observer stopped after task cancellation")
	}
	select {
	case code := <-exits:
		if code != 0 {
			t.Fatalf("exit code = %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing managed session exit")
	}
}

func TestLaunchManaged_ObserverEndAfterStartedReportsLostNotExit(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "lost")
	r := &launcher.Runner{BinPath: os.Args[0], Available: true}
	lost := make(chan struct {
		pid int
		err error
	}, 1)
	exits := make(chan int, 1)
	start, err := r.LaunchManaged(context.Background(), launcher.LaunchSpec{Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player"}, launcher.ManagedHandlers{
		OnExit: func(code int) { exits <- code },
		OnLost: func(pid int, err error) {
			lost <- struct {
				pid int
				err error
			}{pid, err}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.PID != 4343 {
		t.Fatalf("start pid=%d, want 4343", start.PID)
	}
	select {
	case event := <-lost:
		if event.pid != 4343 || event.err == nil || !strings.Contains(event.err.Error(), "without an exit event") {
			t.Fatalf("lost event = %+v", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("observer EOF did not report lost")
	}
	select {
	case code := <-exits:
		t.Fatalf("observer EOF fabricated exit code %d", code)
	default:
	}
}

func TestLaunchManaged_ForwardsAIDebugAndReturnsSession(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "ai-debug")
	runner := &launcher.Runner{BinPath: os.Args[0]}
	start, err := runner.LaunchManaged(context.Background(), launcher.LaunchSpec{AIDebug: true}, launcher.ManagedHandlers{})
	if err != nil || start.DebugSessionID != "12345678-1234-1234-1234-123456789abc" {
		t.Fatalf("managed debug launch = %+v, %v", start, err)
	}
}

func TestLaunchManaged_RejectsStartedResultWithoutPID(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "invalid-started")
	r := &launcher.Runner{BinPath: os.Args[0], Available: true}
	_, err := r.LaunchManaged(context.Background(), launcher.LaunchSpec{Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player"}, launcher.ManagedHandlers{})
	if err == nil || !strings.Contains(err.Error(), "positive pid") {
		t.Fatalf("invalid started result error = %v, want positive-pid rejection", err)
	}
}

func TestLaunchManaged_ReportsLostAtStreamEndBeforeCLIExit(t *testing.T) {
	t.Setenv("MPACK_LAUNCHER_TEST_HELPER", "started-close-stdout")
	pidFile := filepath.Join(t.TempDir(), "pid")
	releaseFile := filepath.Join(t.TempDir(), "release")
	doneFile := filepath.Join(t.TempDir(), "done")
	t.Setenv("MPACK_LAUNCHER_HELPER_PID_FILE", pidFile)
	t.Setenv("MPACK_LAUNCHER_HELPER_RELEASE_FILE", releaseFile)
	t.Setenv("MPACK_LAUNCHER_HELPER_DONE_FILE", doneFile)
	t.Cleanup(func() {
		_ = os.WriteFile(releaseFile, []byte("release"), 0o600)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(doneFile); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})

	r := &launcher.Runner{BinPath: os.Args[0], Available: true}
	lost := make(chan struct {
		pid int
		err error
	}, 1)
	start, err := r.LaunchManaged(context.Background(), launcher.LaunchSpec{Version: "1.20.1", MinecraftDir: t.TempDir(), Username: "Player"}, launcher.ManagedHandlers{
		OnLost: func(pid int, err error) {
			lost <- struct {
				pid int
				err error
			}{pid, err}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if start.PID != 4455 {
		t.Fatalf("started pid=%d, want 4455", start.PID)
	}
	select {
	case event := <-lost:
		if event.pid != 4455 || event.err == nil {
			t.Fatalf("lost event = %+v", event)
		}
		if _, err := os.Stat(doneFile); err == nil {
			t.Fatal("lost was reported only after the launcher helper exited")
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("stream EOF did not report lost while the launcher process remained alive")
	}
	if _, err := os.Stat(pidFile); err != nil {
		t.Fatalf("launcher helper did not reach its post-start gate: %v", err)
	}
}

// TestInstall_OptionalArgsOmitted: loader/mirror empty must not emit empty flags.
func TestInstall_OptionalArgsOmitted(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	joined := `printf '{"type":"result","success":true,"data":{"args":"%s"}}\n' "$*"`
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+joined+"\n"), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	r := &launcher.Runner{BinPath: bin, Available: true}

	data, err := r.Install(context.Background(), "1.20.1", t.TempDir(), "", "", "", "", nil)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if strings.Contains(string(data), "--loader") || strings.Contains(string(data), "--mirror") {
		t.Fatalf("argv = %s, want no empty optional flags", data)
	}
}

// TestRun_CanceledContext: the version manifest download can hang; canceling the
// task must not leave the child process writing into a closed pipe forever.
func TestRun_CanceledContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake launcher uses /bin/sh")
	}
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	// 后台 sleep + wait：sh 不会被 dash 的末命令 exec 优化替换，杀掉 sh 之后
	// sleep 仍持有 stdout 写端 —— 这正是启动器派生 java 后的管道状态。
	script := "#!/bin/sh\n" + "printf '%s\\n' " + shQuote(phaseLine("downloading_assets", "开始下载")) +
		"\nsleep 30 &\nwait\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}
	r := &launcher.Runner{BinPath: bin, Available: true}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := r.Install(ctx, "1.20.1", t.TempDir(), "", "", "", "", nil)
	// WaitDelay=3s：取消后必须在秒级返回；修复前的阻塞读法会等到 sleep 自己结束（30s）。
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("cancel did not stop the run: took %s", took)
	}
	if err == nil {
		t.Fatal("want an error once the binary is killed")
	}
}

// TestNewRunner: env override wins, a real file makes the runner available, and
// a missing binary must report Available=false rather than pretend to work.
func TestNewRunner(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(t.TempDir(), "mpack-launcher")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake launcher: %v", err)
	}

	t.Setenv("MPACK_LAUNCHER_BIN", bin)
	if r := launcher.NewRunner(root); !r.Available || r.BinPath != bin {
		t.Fatalf("env override: got %+v, want %s", r, bin)
	}

	// Workbench-local copy under .tools/launcher/.
	t.Setenv("MPACK_LAUNCHER_BIN", "")
	local := filepath.Join(root, ".tools", "launcher", launcherName())
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(local, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write local launcher: %v", err)
	}
	if r := launcher.NewRunner(root); !r.Available || r.BinPath != local {
		t.Fatalf("local copy: got %+v, want %s", r, local)
	}

	// Nothing anywhere: Available=false, and BinPath still names what was missing.
	os.RemoveAll(local)
	r := launcher.NewRunner(root)
	if r.Available {
		t.Fatalf("want Available=false when no binary exists, got %+v", r)
	}
	if !strings.Contains(r.BinPath, "mpack-launcher") {
		t.Fatalf("BinPath = %q, want it to name the missing binary", r.BinPath)
	}
}

func launcherName() string {
	if runtime.GOOS == "windows" {
		return "mpack-launcher.exe"
	}
	return "mpack-launcher"
}
