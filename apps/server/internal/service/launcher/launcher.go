// Package launcher integrates the mPackLauncher Rust binary as an external
// process. It owns the exec plumbing and JSON Lines protocol parsing; the
// task layer only sees phase events and a final result.
package launcher

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Event is one line of stdout from mPackLauncher.
//
// Type 取值见 launcherCore/src/protocol.rs：phase / log / exit / result。
// Stream 与 Line 只有 log 事件带；Code 只有 exit 事件带。
type Event struct {
	Type    string          `json:"type"`
	Success bool            `json:"success"`
	Phase   string          `json:"phase"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
	Stream  string          `json:"stream"`
	Line    string          `json:"line"`
	Code    int             `json:"code"`
}

// PhaseHandler is called for each phase event emitted by the binary.
type PhaseHandler func(phase, message string)

// Runner executes mPackLauncher commands and streams events.
type Runner struct {
	BinPath string // path to mpack-launcher binary
	// Available is false when no binary was found. Callers must check it before
	// queueing work: a 202 whose task dies on "fork/exec …: no such file or
	// directory" is worse for the user than a synchronous 503.
	Available bool
}

// NewRunner resolves the launcher binary: MPACK_LAUNCHER_BIN wins, then the
// workbench-local copy under .tools/launcher/, then copies reachable from the
// server executable, then PATH. The Windows build is named mpack-launcher.exe;
// on macOS/Linux there is no extension, and the old hardcoded .exe path made
// every install/launch task fail on this machine.
//
// 为什么还要看服务端可执行文件的位置：workbenchRoot 是 `filepath.Dir(dataDir)`，
// 一旦数据目录不在仓库内（例如 -data %TEMP%\mpack-data 的临时实例），
// 仓库里的 .tools/launcher/ 就永远解析不到，install/launch 全报
// 「mpack-launcher 未安装」——2026-10-06 用户实测就是这个症状。
// 服务端二进制自己活在 <root>/.tools/bin/ 下，从它往上找是可靠的。
func NewRunner(workbenchRoot string) *Runner {
	name := "mpack-launcher"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	fallback := filepath.Join(workbenchRoot, ".tools", "launcher", name)
	candidates := []string{os.Getenv("MPACK_LAUNCHER_BIN"), fallback}
	if exe, err := os.Executable(); err == nil {
		binDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(binDir, name),                           // <root>/.tools/bin/<name>
			filepath.Join(filepath.Dir(binDir), "launcher", name), // <root>/.tools/launcher/<name>
		)
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return &Runner{BinPath: candidate, Available: true}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return &Runner{BinPath: p, Available: true}
	}
	// Keep the not-found path in BinPath so the task error still names it.
	return &Runner{BinPath: fallback, Available: false}
}

// Install runs `mpack-launcher install --mc <version> --dir <dir> [--loader <loader>] [--loader-version <v>] [--mirror <mirror>]`.
// phaseFn receives each phase event as it arrives. Returns the final result data.
//
// 旗标名以 launcherCore/src/cli.rs 的 InstallArgs 为准：字段是 `mc`，clap 生成的长选项
// 就是 --mc，并且没有 --version。之前这里发 `install --version 1.20.1`，真实二进制会被
// clap 判成「未知参数 + 缺少必填 --mc」直接退出 2 —— 安装任务在链路测试里之所以全绿，
// 是因为桩只校验版本号、不校验旗标（见 docs/tests 报告 D9）。
func (r *Runner) Install(ctx context.Context, version, minecraftDir string, loader, loaderVersion, mirror, javaPath string, phaseFn PhaseHandler) (json.RawMessage, error) {
	args := []string{"install", "--mc", version, "--dir", minecraftDir}
	if loader != "" {
		args = append(args, "--loader", loader)
	}
	if loaderVersion != "" {
		args = append(args, "--loader-version", loaderVersion)
	}
	if mirror != "" {
		args = append(args, "--mirror", mirror)
	}
	if javaPath != "" {
		args = append(args, "--java", javaPath)
	}
	return r.run(ctx, args, phaseFn)
}

// InstallFromMrpack runs `mpack-launcher install --mrpack <file> --dir <dir>`.
//
// 整合包安装与「装一个空版本」的区别：mc/loader 版本与模组清单都由包内
// modrinth.index.json 决定，调用方只给制品路径。返回的 data 里除 version_id
// 还有 mods/overrides 计数，供任务结果展示。
func (r *Runner) InstallFromMrpack(ctx context.Context, mrpackPath, minecraftDir, mirror, javaPath string, phaseFn PhaseHandler) (json.RawMessage, error) {
	args := []string{"install", "--mrpack", mrpackPath, "--dir", minecraftDir}
	if mirror != "" {
		args = append(args, "--mirror", mirror)
	}
	if javaPath != "" {
		args = append(args, "--java", javaPath)
	}
	return r.run(ctx, args, phaseFn)
}

// LaunchSpec 是一次启动的完整入参。
//
// 收成一个结构体，是因为「内存 + JVM 调优」这一组值同源（都出自内存推荐算法），
// 拆成位置参数之后调用点会长到看不清哪个是哪个。
type LaunchSpec struct {
	Version      string
	MinecraftDir string
	Username     string
	JavaPath     string
	// XmxMB 最大堆；0 表示不注入 -Xmx（由 JVM 自取物理内存的 1/4）。
	XmxMB int
	// XmsMB 初始堆；0 表示不注入。内核会把大于 Xmx 的值压到 Xmx。
	XmsMB int
	// JVMArgs 额外 JVM 参数（GC 调优等）。
	JVMArgs      []string
	AIDebug      bool
	IdentityFile string
}

// Launch runs `mpack-launcher launch --version <v> --dir <d> --username <u>
// [--java <path>] [--xmx <mb>] [--xms <mb>] [--jvm-args "<a b c>"]`.
//
// --xms 与 --jvm-args 在 launcherCore 的 cli.rs 里一直有声明，但 main.rs 长期只消费
// --xmx，另两个被 clap 解析后静默丢弃（记录文档 G-014）。内核侧已接好，这里把口子连上。
func (r *Runner) Launch(ctx context.Context, spec LaunchSpec, phaseFn PhaseHandler) (json.RawMessage, error) {
	args := []string{
		"launch",
		"--version", spec.Version,
		"--dir", spec.MinecraftDir,
		"--username", spec.Username,
	}
	if spec.JavaPath != "" {
		args = append(args, "--java", spec.JavaPath)
	}
	if spec.XmxMB > 0 {
		args = append(args, "--xmx", fmt.Sprintf("%d", spec.XmxMB))
	}
	if spec.XmsMB > 0 {
		args = append(args, "--xms", fmt.Sprintf("%d", spec.XmsMB))
	}
	if len(spec.JVMArgs) > 0 {
		// 用等号形式一次传完：JVM 参数全部以 `-` 开头，分离形式要靠 clap 的
		// allow_hyphen_values 兜（cli.rs 已开），等号形式则没有歧义空间。
		args = append(args, "--jvm-args="+JoinJVMArgs(spec.JVMArgs))
	}
	return r.run(ctx, args, phaseFn)
}

// LaunchStart is the outcome of LaunchManaged: the pid of the game and whether
// the kernel is still holding the process (managed) or already let it go.
// LaunchRejected proves that the kernel refused to start the game.
type LaunchRejected struct{ Cause error }

func (e *LaunchRejected) Error() string { return e.Cause.Error() }
func (e *LaunchRejected) Unwrap() error { return e.Cause }

type LaunchStart struct {
	PID            int
	Managed        bool
	DebugSessionID string
}

// ManagedHandlers receives the stream of a managed launch. OnLog is called for
// every line the game writes; OnExit fires once, when the game process ends.
type ManagedHandlers struct {
	OnPhase func(phase, message string)
	OnLog   func(stream, line string)
	OnExit  func(code int)
	// OnLost reports that the launcher observer ended without an exit event.
	// The PID is retained as evidence; this does not stop the game process.
	OnLost func(pid int, cause error)
}

// LaunchManaged starts the game through the kernel in --wait mode and returns as
// soon as the pid is known. The kernel process stays alive for the whole game,
// piping every line to OnLog; the caller's task therefore finishes in
// milliseconds while the session keeps collecting output.
//
// 为什么不能用 exec.CommandContext(taskCtx)：任务一结束 ctx 就被取消，内核会被杀，
// 日志流随即断掉，而且游戏可能跟着被带走。托管进程必须活过任务，所以要一个
// 不受任务 ctx 约束的进程，靠 Close() 显式收尾。
func (r *Runner) LaunchManaged(ctx context.Context, spec LaunchSpec, h ManagedHandlers) (LaunchStart, error) {
	if err := ctx.Err(); err != nil {
		return LaunchStart{}, err
	}
	args := []string{
		"launch",
		"--version", spec.Version,
		"--dir", spec.MinecraftDir,
		"--username", spec.Username,
		"--wait",
	}
	if spec.AIDebug {
		args = append(args, "--ai-debug")
	}
	if spec.JavaPath != "" {
		args = append(args, "--java", spec.JavaPath)
	}
	if spec.XmxMB > 0 {
		args = append(args, "--xmx", fmt.Sprintf("%d", spec.XmxMB))
	}
	if spec.XmsMB > 0 {
		args = append(args, "--xms", fmt.Sprintf("%d", spec.XmsMB))
	}
	if len(spec.JVMArgs) > 0 {
		args = append(args, "--jvm-args="+JoinJVMArgs(spec.JVMArgs))
	}

	cmd := exec.Command(r.BinPath, args...)
	if spec.IdentityFile != "" {
		cmd.Env = append(cmd.Environ(), "MPACK_LAUNCH_IDENTITY="+spec.IdentityFile)
	}
	cmd.WaitDelay = 3 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return LaunchStart{}, fmt.Errorf("create stdout pipe: %w", err)
	}
	cmd.Stderr = os.Stderr

	if err := ctx.Err(); err != nil {
		_ = stdout.Close()
		return LaunchStart{}, err
	}

	processes, err := startProcessTree(cmd)
	if err != nil {
		return LaunchStart{}, fmt.Errorf("start mpack-launcher: %w", err)
	}

	started := make(chan LaunchStart, 1)
	failed := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		resultSeen := false
		exitSeen := false
		startedPID := 0
	scanLoop:
		for scanner.Scan() {
			raw := scanner.Bytes()
			if len(raw) == 0 {
				continue
			}
			var ev Event
			if err := json.Unmarshal(raw, &ev); err != nil {
				continue
			}
			switch ev.Type {
			case "phase":
				if h.OnPhase != nil {
					h.OnPhase(ev.Phase, ev.Message)
				}
			case "log":
				if h.OnLog != nil {
					h.OnLog(ev.Stream, ev.Line)
				}
			case "exit":
				if startedPID == 0 || exitSeen {
					continue
				}
				exitSeen = true
				if h.OnExit != nil {
					h.OnExit(ev.Code)
				}
			case "result":
				if resultSeen {
					continue
				}
				if !ev.Success {
					select {
					case failed <- &LaunchRejected{Cause: fmt.Errorf("%s: %s", ev.Error, ev.Message)}:
					default:
					}
					resultSeen = true
					processes.terminate()
					break scanLoop
				}
				var info struct {
					PID            int    `json:"pid"`
					Managed        bool   `json:"managed"`
					DebugSessionID string `json:"debugSessionId"`
				}
				if err := json.Unmarshal(ev.Data, &info); err != nil || info.PID <= 0 || !info.Managed {
					if err == nil {
						err = fmt.Errorf("managed launch result must include a positive pid and managed=true")
					}
					select {
					case failed <- fmt.Errorf("invalid managed launch result: %w", err):
					default:
					}
					resultSeen = true
					processes.terminate()
					break scanLoop
				}
				if err := ctx.Err(); err != nil {
					failed <- err
					resultSeen = true
					processes.terminate()
					break scanLoop
				}
				startedPID = info.PID
				select {
				case started <- LaunchStart{PID: info.PID, Managed: info.Managed, DebugSessionID: info.DebugSessionID}:
				default:
				}
				resultSeen = true
				// 继续读：result 不是流的终点，后面还有整场游戏的 log 与 exit。
			}
		}
		scanErr := scanner.Err()
		if scanErr != nil && startedPID == 0 {
			processes.terminate()
			select {
			case failed <- fmt.Errorf("read launcher stdout: %w", scanErr):
			default:
			}
		}
		reaped := make(chan error, 1)
		// Start process reaping only after stdout reaches EOF/error. os/exec
		// requires StdoutPipe to be drained before Wait; after this point the
		// dedicated reaper owns cmd.Wait independently of the launch task.
		go func() {
			waitErr := cmd.Wait()
			processes.close()
			reaped <- waitErr
			close(finished)
		}()
		if startedPID > 0 && !exitSeen && h.OnLost != nil {
			cause := scanErr
			if cause == nil {
				cause = fmt.Errorf("mpack-launcher observer stream ended without an exit event")
			}
			h.OnLost(startedPID, cause)
		}
		if startedPID == 0 && scanErr == nil && !resultSeen {
			waitErr := <-reaped
			err := fmt.Errorf("mpack-launcher exited without a launch result: %v", waitErr)
			select {
			case failed <- err:
			default:
			}
		}
	}()

	cleanupBeforeStart := func(cause error) error {
		processes.terminate()
		select {
		case <-finished:
			return cause
		case <-time.After(3 * time.Second):
			return fmt.Errorf("%v (process cleanup not confirmed after 3s)", cause)
		}
	}

	timer := time.NewTimer(120 * time.Second)
	defer timer.Stop()
	select {
	case st := <-started:
		return st, nil
	case err := <-failed:
		return LaunchStart{}, cleanupBeforeStart(err)
	case <-ctx.Done():
		// Only a result already observed by the scanner completes the
		// handoff. A canceled invocation cannot wait for a future start.
		select {
		case st := <-started:
			return st, nil
		default:
		}
		processes.terminate()
		// The stream scanner hands cmd.Wait to its independent reaper at EOF;
		// do not return from pre-start cancellation until that reaper confirms.
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			return LaunchStart{}, fmt.Errorf("mpack-launcher 已取消: %w (process cleanup not confirmed after 3s)", ctx.Err())
		}
		return LaunchStart{}, fmt.Errorf("mpack-launcher 已取消: %w", ctx.Err())
	case <-timer.C:
		processes.terminate()
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			return LaunchStart{}, fmt.Errorf("mpack-launcher 在 120s 内没有返回启动结果 (process cleanup not confirmed after 3s)")
		}
		return LaunchStart{}, fmt.Errorf("mpack-launcher 在 120s 内没有返回启动结果")
	}
}

// run executes the binary and parses JSON Lines from stdout.
func (r *Runner) run(ctx context.Context, args []string, phaseFn PhaseHandler) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.Command(r.BinPath, args...)
	cmd.WaitDelay = 3 * time.Second
	// Own the stdout pipe independently from cmd.Wait so a fast process exit
	// cannot close the read end before the terminal JSON is consumed.
	stdout, childStdout, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	cmd.Stdout = childStdout
	stderr := &diagnosticTail{bytes: make([]byte, 0, maxLauncherDiagnostic)}
	cmd.Stderr = stderr

	processes, err := startProcessTree(cmd)
	_ = childStdout.Close()
	if err != nil {
		_ = stdout.Close()
		return nil, fmt.Errorf("start mpack-launcher: %w", err)
	}

	delivered := make(chan scanResult, 1)
	scanned := make(chan struct{})
	go func() {
		defer close(scanned)
		defer stdout.Close()
		scanStdout(stdout, phaseFn, delivered)
	}()

	reaped := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		processes.close()
		close(reaped)
		// A detached game can inherit stdout. Keep a brief window for buffered
		// protocol events, then release the scanner if the pipe stays open.
		select {
		case <-scanned:
		case <-time.After(cmd.WaitDelay):
			_ = stdout.Close()
		}
	}()

	select {
	case ev := <-delivered:
		if ev.err != nil {
			processes.terminate()
			<-reaped
			return nil, ev.err
		}
		if len(ev.data) > 0 {
			return ev.data, nil
		}
		// EOF without a result is a protocol failure. A launcher that closed
		// stdout but kept running must not pin this invocation indefinitely.
		select {
		case <-reaped:
		case <-ctx.Done():
			processes.terminate()
			<-reaped
			return nil, fmt.Errorf("mpack-launcher 已取消: %w", ctx.Err())
		case <-time.After(cmd.WaitDelay):
			processes.terminate()
			<-reaped
		}
		if waitErr != nil {
			return nil, fmt.Errorf("mpack-launcher exited: %w (stderr: %s)", waitErr, stderr.bytes)
		}
		return nil, fmt.Errorf("mpack-launcher 退出但没有返回 result (stderr: %s)", stderr.bytes)
	case <-ctx.Done():
		processes.terminate()
		<-reaped
		_ = stdout.Close()
		return nil, fmt.Errorf("mpack-launcher 已取消: %w", ctx.Err())
	}
}

const maxLauncherDiagnostic = 16 * 1024

type diagnosticTail struct {
	bytes []byte
}

func (d *diagnosticTail) Write(p []byte) (int, error) {
	n := len(p)
	if n >= maxLauncherDiagnostic {
		d.bytes = append(d.bytes[:0], p[n-maxLauncherDiagnostic:]...)
		return n, nil
	}
	if excess := len(d.bytes) + n - maxLauncherDiagnostic; excess > 0 {
		d.bytes = d.bytes[:copy(d.bytes, d.bytes[excess:])]
	}
	d.bytes = append(d.bytes, p...)
	return n, nil
}

type scanResult struct {
	data json.RawMessage
	err  error
}

// scanStdout parses the launcher's JSON Lines protocol (launcherCore/src/protocol.rs):
// {"type":"phase",...} events stream out as they arrive and the single
// {"type":"result",...} line decides the task outcome.
//
// 交付语义（一次 run 只会投递一次）：解析到 result 立即投递并返回；干净 EOF 投递零值；
// 读取出错投递错误。**故意不等 EOF 之后才投递** —— 调用方不能以管道 EOF 判定任务结束。
func scanStdout(stdout io.Reader, phaseFn PhaseHandler, out chan<- scanResult) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var ev Event
		if err := json.Unmarshal(line, &ev); err != nil {
			// Non-JSON line (e.g. cargo output in debug builds) — skip.
			continue
		}
		switch ev.Type {
		case "phase":
			if phaseFn != nil {
				phaseFn(ev.Phase, ev.Message)
			}
		case "result":
			if ev.Success {
				out <- scanResult{data: ev.Data}
			} else {
				out <- scanResult{err: fmt.Errorf("%s: %s", ev.Error, ev.Message)}
			}
			return
		}
	}
	if err := scanner.Err(); err != nil {
		out <- scanResult{err: fmt.Errorf("read stdout: %w", err)}
		return
	}
	out <- scanResult{}
}
