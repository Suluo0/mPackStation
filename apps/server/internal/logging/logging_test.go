package logging

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testLogger(t *testing.T) *Logger {
	t.Helper()
	dir := t.TempDir()
	now := time.Date(2026, 10, 6, 21, 30, 0, 0, time.UTC)
	l, err := New(Options{Dir: filepath.Join(dir, "logs"), Level: LevelInfo, MaxBytes: 256, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// 日志要落到当天的文件里，且行格式是 `time LEVEL msg key=value`。
func TestWritesToDailyFile(t *testing.T) {
	l := testLogger(t)
	// File rotation and the record timestamp have independent clocks. Use an
	// explicit record time on a different date, so this test never depends on today.
	recordedAt := time.Date(2026, 10, 5, 12, 34, 56, 0, time.UTC)
	record := slog.NewRecord(recordedAt, slog.LevelInfo, "hello", 0)
	record.AddAttrs(slog.String("k", "v"))
	if err := l.Handle(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	path := filepath.Join(filepath.Dir(l.core.dir), "logs", "mpackstation-2026-10-06.log")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	line := string(b)
	fields := strings.Fields(line)
	if len(fields) == 0 {
		t.Fatal("empty log record")
	}
	stamp, err := time.Parse(time.RFC3339Nano, fields[0])
	if err != nil || !stamp.Equal(recordedAt) {
		t.Fatalf("record timestamp=%q, want %s: %v", line, recordedAt, err)
	}
	for _, want := range []string{"INFO", "hello", "k=v"} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line %q missing %q", line, want)
		}
	}
	if !strings.HasSuffix(strings.TrimRight(line, "\n"), "k=v") {
		t.Fatalf("line should end with the attr, got %q", line)
	}
}

// 阈值以下的条目必须被丢掉：这是「有等级」的实际含义。
func TestLevelFilter(t *testing.T) {
	l := testLogger(t)
	s := slog.New(l)
	s.Debug("should-be-dropped")
	s.Info("kept")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 || entries[0].Message != "kept" {
		t.Fatalf("level filter failed, got %#v", entries)
	}
}

// debug 档要能把 debug 也放出来。
func TestDebugLevelEnabled(t *testing.T) {
	dir := t.TempDir()
	l, err := New(Options{Dir: dir, Level: LevelDebug})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	slog.New(l).Debug("verbose")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 || entries[0].Level != "DEBUG" {
		t.Fatalf("debug not enabled, got %#v", entries)
	}
}

// request_id 要能从 context 自动带上，不必每个调用点手写。
func TestRequestIDFromContext(t *testing.T) {
	l := testLogger(t)
	ctx := WithRequestID(context.Background(), "req-abc")
	slog.New(l).InfoContext(ctx, "with id")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 || !strings.Contains(entries[0].Line, "request_id=req-abc") {
		t.Fatalf("request id missing: %#v", entries)
	}
}

// Tail 的 since 语义：只拿增量，返回的最大序号可以喂回下一次。
func TestTailSinceAndNext(t *testing.T) {
	l := testLogger(t)
	s := slog.New(l)
	s.Info("one")
	s.Info("two")
	first, next := l.Tail(0, 0)
	if len(first) != 2 || next != 2 {
		t.Fatalf("want 2 entries, next=2; got %d entries next=%d", len(first), next)
	}
	s.Info("three")
	inc, next2 := l.Tail(next, 0)
	if len(inc) != 1 || inc[0].Message != "three" || next2 != 3 {
		t.Fatalf("incremental tail failed: %#v next=%d", inc, next2)
	}
}

// 换行必须被转义，否则「一条日志一行」不成立，NDJSON 解析会崩。
func TestMultilineMessageIsEscaped(t *testing.T) {
	l := testLogger(t)
	slog.New(l).Info("line1\nline2")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 {
		t.Fatalf("want 1 entry, got %d", len(entries))
	}
	if strings.Contains(entries[0].Line, "\n") {
		t.Fatalf("newline not escaped: %q", entries[0].Line)
	}
	if !strings.Contains(entries[0].Line, `line1\nline2`) {
		t.Fatalf("escaped form wrong: %q", entries[0].Line)
	}
}

// 超限要轮转出 `.1` 文件，避免长跑把盘写满。
func TestRotatesOnSizeLimit(t *testing.T) {
	dir := t.TempDir()
	fixed := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	l, err := New(Options{Dir: dir, Level: LevelInfo, MaxBytes: 120, Now: func() time.Time { return fixed }})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := slog.New(l)
	for i := 0; i < 20; i++ {
		s.Info("padding padding padding padding padding")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected rotation to produce >1 file, got %d", len(entries))
	}
	rotated := false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".1.log") {
			rotated = true
		}
	}
	if !rotated {
		t.Fatalf("no .1.log found: %v", entries)
	}
}

// 派生 handler（With）共享同一份底层状态，不会各写各的文件。
func TestWithAttrsSharesSink(t *testing.T) {
	l := testLogger(t)
	s := slog.New(l).With("component", "task")
	s.Info("derived")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 || !strings.Contains(entries[0].Line, "component=task") {
		t.Fatalf("derived handler lost attrs or sink: %#v", entries)
	}
}

// 目录为空时只进内存，不落盘也不报错（无盘/测试环境）。
func TestNoDirWorksInMemoryOnly(t *testing.T) {
	l, err := New(Options{Level: LevelInfo})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	slog.New(l).Error("boom", "err", "detail")
	entries, _ := l.Tail(0, 0)
	if len(entries) != 1 || entries[0].Level != "ERROR" {
		t.Fatalf("in-memory logging broken: %#v", entries)
	}
}

// ParseLevel 的容错：不认识的值退回 info，而不是把日志关掉。
func TestParseLevelFallback(t *testing.T) {
	cases := map[string]Level{
		"error": LevelError, "warn": LevelWarn, "warning": LevelWarn,
		"debug": LevelDebug, "trace": LevelDebug, "": LevelInfo, "nonsense": LevelInfo,
	}
	for in, want := range cases {
		if got := ParseLevel(in); got != want {
			t.Fatalf("ParseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}
