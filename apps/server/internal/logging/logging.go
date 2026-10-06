// Package logging 提供带等级、可轮转、能按需回看的文件日志。
//
// 为什么不用 slog 默认的 TextHandler 了事：这一版用户的核心诉求是
// 「出问题时能看到足够多的断点」。默认 handler 只有 INFO 一个等级、
// 只写 stderr（进程一关就没了），于是任务失败只落库不落日志，
// 排查要反查 DB —— 这正是要修的东西。所以这里自己实现 Handler：
//
//   - 四个等级（error/warn/info/debug），阈值可配（MPACK_LOG_LEVEL）
//   - 同时写文件（<dataDir>/logs/mpackstation-YYYY-MM-DD.log，按天 + 按大小轮转）
//     与 stdout（dev 时直接看得见）
//   - 每个条目自动带上 context 里的 request_id，跨层透传
//   - 最近 N 条留一份内存环形缓冲，供 GET /api/logs/tail 回看，
//     不必按请求去读文件
//
// 日志不落表：这是用户 2026-10-06 的明确口径（表的访问模式是结构化查询，
// 日志是「按时间追加 + 按时间回看」，文件天然合适）。
package logging

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Level 是日志等级。数值越大越啰嗦。
type Level int

const (
	LevelError Level = iota
	LevelWarn
	LevelInfo
	LevelDebug
)

func (l Level) String() string {
	switch l {
	case LevelError:
		return "ERROR"
	case LevelWarn:
		return "WARN"
	case LevelDebug:
		return "DEBUG"
	default:
		return "INFO"
	}
}

func (l Level) slogLevel() slog.Level {
	switch l {
	case LevelError:
		return slog.LevelError
	case LevelWarn:
		return slog.LevelWarn
	case LevelDebug:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// levelOfSlog 把 slog 等级收敛到本包的四个档。
func levelOfSlog(level slog.Level) Level {
	switch {
	case level >= slog.LevelError:
		return LevelError
	case level >= slog.LevelWarn:
		return LevelWarn
	case level <= slog.LevelDebug:
		return LevelDebug
	default:
		return LevelInfo
	}
}

// ParseLevel 解析 MPACK_LOG_LEVEL 的取值。无法识别时退回 info。
func ParseLevel(raw string) Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "error":
		return LevelError
	case "warn", "warning":
		return LevelWarn
	case "debug", "trace":
		return LevelDebug
	default:
		return LevelInfo
	}
}

// Options 描述日志的落点与容量。
type Options struct {
	// Dir 是日志目录；为空表示只写 stdout（测试与无盘环境）。
	Dir string
	// Level 是输出阈值。
	Level Level
	// MaxBytes 是单个日志文件的字节上限，超过则轮转出 .1/.2 后缀。
	// 0 表示用默认值 16 MiB。
	MaxBytes int64
	// Ring 是内存环形缓冲保留的条目数。0 表示默认 2000。
	Ring int
	// Now 可注入时钟，测试用。
	Now func() time.Time
	// Stdout 也可单独指定（测试用），为 nil 时取 os.Stdout。
	Stdout io.Writer
	// Install 为 true 时把本 logger 设为 slog 默认并接管标准库 log。
	Install bool
}

const (
	defaultMaxBytes int64 = 16 << 20
	defaultRing           = 2000
)

// Line 是环形缓冲里的一条日志，也是 /api/logs/tail 的返回单元。
type Line struct {
	Seq     uint64 `json:"seq"`
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
	Line    string `json:"line"`
}

// core 是所有派生 handler 共享的状态（文件句柄 + 环形缓冲 + 序号）。
type core struct {
	mu      sync.Mutex
	dir     string
	max     int64
	now     func() time.Time
	file    *os.File
	fileDay string
	fileSeq int
	fileLen int64
	ring    []Line
	ringPos int
	ringLen int
	seq     uint64
}

// Logger 同时是 slog.Handler 与「可回看的日志缓冲」。
type Logger struct {
	core  *core
	level Level
	attrs []slog.Attr
	group string
}

// New 构造 Logger，不产生全局副作用（Install 为 true 时才安装）。
func New(opts Options) (*Logger, error) {
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxBytes
	}
	if opts.Ring <= 0 {
		opts.Ring = defaultRing
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	c := &core{
		dir: opts.Dir, max: opts.MaxBytes, now: opts.Now,
		ring: make([]Line, opts.Ring),
	}
	l := &Logger{core: c, level: opts.Level}
	if opts.Dir != "" {
		if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
			return nil, fmt.Errorf("create log dir: %w", err)
		}
		c.mu.Lock()
		err := c.rotateLocked()
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	if opts.Install {
		slog.SetDefault(slog.New(l))
		// 标准库 log 的调用点（main.go 与各处 log.Printf）也一并收进来，
		// 否则它们会落在 stderr 且没有等级、没有 request_id。
		out := opts.Stdout
		if out == nil {
			out = os.Stdout
		}
		log.SetOutput(io.MultiWriter(&slogWriter{l: l}, out))
		log.SetFlags(0)
	}
	return l, nil
}

// Nop 返回一个只进环形缓冲、不落盘的 logger（测试与 -data 不可写时兜底）。
func Nop() *Logger {
	l, err := New(Options{Level: LevelInfo, Stdout: io.Discard})
	if err != nil {
		return &Logger{core: &core{max: defaultMaxBytes, now: time.Now, ring: make([]Line, defaultRing)}, level: LevelInfo}
	}
	return l
}

// Close 关闭底层文件。
func (l *Logger) Close() error {
	c := l.core
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file != nil {
		err := c.file.Close()
		c.file = nil
		return err
	}
	return nil
}

// Level 返回当前阈值。
func (l *Logger) Level() Level { return l.level }

// Enabled 实现 slog.Handler。
func (l *Logger) Enabled(_ context.Context, level slog.Level) bool {
	return levelOfSlog(level) <= l.level
}

// Handle 实现 slog.Handler。
func (l *Logger) Handle(ctx context.Context, r slog.Record) error {
	if !l.Enabled(ctx, r.Level) {
		return nil
	}
	line := l.format(ctx, r)
	l.write(line, levelOfSlog(r.Level), r.Message)
	return nil
}

// WithAttrs 实现 slog.Handler：派生 handler 共享同一份底层状态。
func (l *Logger) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := &Logger{core: l.core, level: l.level, group: l.group}
	next.attrs = append(append([]slog.Attr{}, l.attrs...), attrs...)
	return next
}

// WithGroup 实现 slog.Handler。本实现的格式是扁平的 key=value，
// 分组只作为前缀拼进键名，以保持「一条日志一行」的可读性。
func (l *Logger) WithGroup(name string) slog.Handler {
	next := &Logger{core: l.core, level: l.level, attrs: l.attrs}
	if l.group == "" {
		next.group = name
	} else {
		next.group = l.group + "." + name
	}
	return next
}

// format 把一条 record 展平成 `time LEVEL msg key=value…` 的一行。
func (l *Logger) format(ctx context.Context, r slog.Record) string {
	var b strings.Builder
	b.WriteString(r.Time.Format("2006-01-02T15:04:05.000Z07:00"))
	b.WriteByte(' ')
	b.WriteString(levelOfSlog(r.Level).String())
	b.WriteByte(' ')
	if l.group != "" {
		b.WriteString(l.group)
		b.WriteByte('.')
	}
	b.WriteString(sanitize(r.Message))
	writeAttr := func(a slog.Attr) bool {
		if a.Key == "" {
			return true
		}
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteByte('=')
		b.WriteString(sanitize(formatValue(a.Value)))
		return true
	}
	for _, a := range l.attrs {
		writeAttr(a)
	}
	r.Attrs(writeAttr)
	// request_id 是跨层关联的主键：调用方不必每条都手动带，
	// 从 context 里取，取不到就不写这个键。
	if id := RequestID(ctx); id != "" {
		b.WriteString(" request_id=")
		b.WriteString(id)
	}
	return b.String()
}

// write 落盘 + 进环形缓冲。
func (l *Logger) write(line string, lvl Level, msg string) {
	c := l.core
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	now := c.now()
	if c.dir != "" {
		if err := c.rotateLocked(); err == nil && c.file != nil {
			n, _ := c.file.WriteString(line + "\n")
			c.fileLen += int64(n)
		}
	}
	entry := Line{Seq: c.seq, Time: now.Format(time.RFC3339Nano), Level: lvl.String(), Message: msg, Line: line}
	c.ring[c.ringPos] = entry
	c.ringPos = (c.ringPos + 1) % len(c.ring)
	if c.ringLen < len(c.ring) {
		c.ringLen++
	}
}

// rotateLocked 在「跨天」或「超限」时换文件。调用方必须已持有锁。
func (c *core) rotateLocked() error {
	if c.dir == "" {
		return nil
	}
	day := c.now().Format("2006-01-02")
	need := c.file == nil || c.fileDay != day || c.fileLen >= c.max
	if !need {
		return nil
	}
	if c.file != nil {
		_ = c.file.Close()
		c.file = nil
	}
	if c.fileDay != day {
		c.fileDay = day
		c.fileSeq = 0
	} else {
		c.fileSeq++
	}
	name := fmt.Sprintf("mpackstation-%s.log", day)
	if c.fileSeq > 0 {
		name = fmt.Sprintf("mpackstation-%s.%d.log", day, c.fileSeq)
	}
	f, err := os.OpenFile(filepath.Join(c.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	c.file = f
	c.fileLen = 0
	if info, serr := f.Stat(); serr == nil {
		c.fileLen = info.Size()
	}
	return nil
}

// Tail 返回序号大于 since 的日志，最多 limit 条（limit<=0 表示不设上限）。
//
// 返回的第二值是「当前最大序号」，调用方下次传它即可只拿增量。
func (l *Logger) Tail(since uint64, limit int) ([]Line, uint64) {
	c := l.core
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Line, 0, c.ringLen)
	start := 0
	if c.ringLen == len(c.ring) {
		start = c.ringPos
	}
	for i := 0; i < c.ringLen; i++ {
		entry := c.ring[(start+i)%len(c.ring)]
		if entry.Seq <= since {
			continue
		}
		out = append(out, entry)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, c.seq
}

// ---------- request id 透传 ----------

type requestIDKey struct{}

// WithRequestID 把请求关联号塞进 context，后续任何一层的日志都会自动带上它。
// 独立成在 logging 包，是为了让 service / task 层不必 import httpapi。
func WithRequestID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID 从 context 读取请求关联号。
func RequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, ok := ctx.Value(requestIDKey{}).(string); ok {
		return id
	}
	return ""
}

// ---------- 辅助 ----------

// sanitize 把换行与制表符换成转义序列，保证「一条日志一行」。
func sanitize(s string) string {
	if !strings.ContainsAny(s, "\n\r\t") {
		return s
	}
	return strings.NewReplacer("\n", "\\n", "\r", "\\r", "\t", "\\t").Replace(s)
}

func formatValue(v slog.Value) string {
	switch v.Kind() {
	case slog.KindString:
		s := v.String()
		if strings.ContainsAny(s, " \n\r\t") {
			return strconv.Quote(s)
		}
		return s
	case slog.KindTime:
		return v.Time().Format(time.RFC3339)
	case slog.KindDuration:
		return v.Duration().String()
	default:
		return fmt.Sprint(v.Any())
	}
}

// slogWriter 让标准库 log 的输出也进入同一个文件与环形缓冲。
type slogWriter struct{ l *Logger }

func (w *slogWriter) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\n")
	c := w.l.core
	c.mu.Lock()
	now := c.now()
	c.mu.Unlock()
	w.l.write(w.l.format(context.Background(), slog.NewRecord(now, slog.LevelInfo, msg, 0)), LevelInfo, msg)
	return len(p), nil
}
