package service

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// RunSessionLine is one line of game output (or one system note we inject).
// Level is parsed from the log4j2 pattern Minecraft loaders emit:
//
//	[22:04:13] [main/INFO] [neoforge]: message
//	[22:04:13] [Render thread/WARN]: message
//
// Lines that do not match keep Level=RAW so nothing is ever dropped — the run
// bar renders RAW in the muted colour instead of hiding it.
type RunSessionLine struct {
	Seq    int64  `json:"seq"`
	At     int64  `json:"at"`
	Stream string `json:"stream"` // stdout | stderr | system
	Level  string `json:"level"`  // TRACE|DEBUG|INFO|WARN|ERROR|FATAL|RAW
	Text   string `json:"text"`
}

// RunSessionState is the wire form of a session for the run bar.
type RunSessionState struct {
	ID               string `json:"id"`
	PackID           string `json:"packId"`
	MinecraftDir     string `json:"minecraftDir"`
	VersionID        string `json:"versionId"`
	PID              int    `json:"pid"`
	Status           string `json:"status"` // starting|running|exited|failed|lost
	StartedAt        int64  `json:"startedAt"`
	EndedAt          *int64 `json:"endedAt"`
	ExitCode         *int   `json:"exitCode"`
	Error            string `json:"error"`
	LineCount        int64  `json:"lineCount"`
	Observing        bool   `json:"observing"`
	CanStop          bool   `json:"canStop"`
	CanConfirmClosed bool   `json:"canConfirmClosed"`
	StoppedByUser    bool   `json:"stoppedByUser,omitempty"`
}

// RunSessionReplay keeps the existing lines payload while making bounded
// replay loss visible. ThroughSeq is a snapshot watermark callers can use to
// replay a stable prefix before switching to live delivery.
type RunSessionReplay struct {
	Lines       []RunSessionLine `json:"lines"`
	ReplayGap   bool             `json:"replayGap"`
	EarliestSeq int64            `json:"earliestSeq"`
	ThroughSeq  int64            `json:"throughSeq"`
}

var mcLevelPattern = regexp.MustCompile(`\[[^\]]*/([A-Za-z]+)\]`)
var runSessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var ErrInvalidRunSessionID = errors.New("invalid run session id")

const maxRunSessionReadBytes = 16 << 20

// parseMinecraftLevel extracts the log4j level from a game line. It only looks
// at the first two bracket groups so a mod name in later brackets cannot be
// mistaken for a level (e.g. "[mod/ERROR]" appearing as the third group).
func parseMinecraftLevel(line string) string {
	matches := mcLevelPattern.FindAllStringSubmatch(line, 2)
	for _, m := range matches {
		switch strings.ToUpper(m[1]) {
		case "TRACE", "DEBUG", "INFO", "WARN", "WARNING", "ERROR", "FATAL":
			lv := strings.ToUpper(m[1])
			if lv == "WARNING" {
				lv = "WARN"
			}
			return lv
		}
	}
	return "RAW"
}

// RunSessionHub owns live sessions: their append-only NDJSON log files and the
// fan-out to SSE subscribers. Sessions are per-process; the log file is the
// durable part, so a server restart can still replay what happened.
type RunSessionHub struct {
	mu        sync.Mutex
	dir       string
	bornAt    time.Time
	observers map[string]struct{}
	seqs      map[string]int64
	live      map[string]map[chan RunSessionLine]struct{}
	closing   map[string]struct{}
}

// NewRunSessionHub creates the hub and its log directory.
func NewRunSessionHub(dataDir string) *RunSessionHub {
	dir := filepath.Join(dataDir, "run-sessions")
	_ = os.MkdirAll(dir, 0o755)
	return &RunSessionHub{
		dir:       dir,
		bornAt:    time.Now(),
		observers: map[string]struct{}{},
		seqs:      map[string]int64{},
		live:      map[string]map[chan RunSessionLine]struct{}{},
		closing:   map[string]struct{}{},
	}
}

func (h *RunSessionHub) identityPath(sessionID string) string {
	return filepath.Join(h.dir, sessionID+".identity")
}

func (h *RunSessionHub) path(sessionID string) string {
	return filepath.Join(h.dir, sessionID+".ndjson")
}

// Append writes one line to the session log and pushes it to subscribers.
// Seq is assigned under the hub lock so the file and the stream never disagree.
func (h *RunSessionHub) Append(sessionID string, line RunSessionLine) {
	if !runSessionIDPattern.MatchString(sessionID) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, closed := h.closing[sessionID]; closed {
		return
	}
	line.Seq = h.seqs[sessionID] + 1

	if f, err := os.OpenFile(h.path(sessionID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		encoded, marshalErr := json.Marshal(line)
		if marshalErr == nil {
			encoded = append(encoded, '\n')
			var n int
			n, marshalErr = f.Write(encoded)
			if marshalErr == nil && n != len(encoded) {
				marshalErr = io.ErrShortWrite
			}
		}
		closeErr := f.Close()
		if marshalErr != nil || closeErr != nil {
			slog.Warn("run session append failed", "session", sessionID, "error", errors.Join(marshalErr, closeErr))
			return
		}
	} else {
		slog.Warn("run session append failed", "session", sessionID, "error", err)
		return
	}
	h.seqs[sessionID] = line.Seq

	for ch := range h.live[sessionID] {
		select {
		case ch <- line:
		default:
			// A slow subscriber must not stall the reader that feeds every
			// other subscriber; drop the line rather than block the game.
		}
	}
}

// Subscribe registers a channel that receives lines appended from now on.
// If the session already ended the channel is closed immediately, so the SSE
// handler falls through to its "end" event instead of hanging forever.
func (h *RunSessionHub) Subscribe(sessionID string) (chan RunSessionLine, func()) {
	ch := make(chan RunSessionLine, 256)
	if !runSessionIDPattern.MatchString(sessionID) {
		close(ch)
		return ch, func() {}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, done := h.closing[sessionID]; done {
		close(ch)
		return ch, func() {}
	}
	if h.live[sessionID] == nil {
		h.live[sessionID] = map[chan RunSessionLine]struct{}{}
	}
	h.live[sessionID][ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.live[sessionID], ch)
	}
}

// CloseSession drops subscribers after the session ends.
func (h *RunSessionHub) CloseSession(sessionID string) {
	if !runSessionIDPattern.MatchString(sessionID) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.live[sessionID] {
		close(ch)
	}
	delete(h.live, sessionID)
	delete(h.observers, sessionID)
	h.closing[sessionID] = struct{}{}
}

// IsLive reports whether this process currently owns a session observer.
func (h *RunSessionHub) IsLive(sessionID string) bool {
	if !runSessionIDPattern.MatchString(sessionID) {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.observers[sessionID]
	return ok
}

// ReadReplay returns a bounded replay tail and reports when the requested
// sequence predates the available byte/line window. Replay is capped at 16 MiB
// and 10,000 records; consumers must treat ReplayGap as missing history.
func (h *RunSessionHub) ReadReplay(sessionID string, since int64, limit int) (RunSessionReplay, error) {
	replay := RunSessionReplay{Lines: []RunSessionLine{}}
	if !runSessionIDPattern.MatchString(sessionID) {
		return replay, ErrInvalidRunSessionID
	}
	h.mu.Lock()
	replay.ThroughSeq = h.seqs[sessionID]
	h.mu.Unlock()
	f, err := os.Open(h.path(sessionID))
	if err != nil {
		if os.IsNotExist(err) {
			return replay, nil
		}
		return replay, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return replay, err
	}
	if limit <= 0 {
		limit = 2000
	}
	if limit > 10_000 {
		limit = 10_000
	}
	start := info.Size() - maxRunSessionReadBytes
	if start < 0 {
		start = 0
	}
	reader := io.NewSectionReader(f, start, info.Size()-start)
	all := make([]RunSessionLine, 0, limit)
	next := 0
	wrapped := false
	var lastSeq int64
	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	if start > 0 {
		var previous [1]byte
		_, readErr := f.ReadAt(previous[:], start-1)
		if readErr != nil && readErr != io.EOF {
			return replay, readErr
		}
		if previous[0] != '\n' {
			// The first fragment begins in the middle of a line. Drop only that
			// fragment; if the window starts on a line boundary, keep the line.
			_ = sc.Scan()
		}
	}
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var line RunSessionLine
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			continue
		}
		if line.Seq > lastSeq {
			lastSeq = line.Seq
		}
		if line.Seq > since {
			if len(all) < limit {
				all = append(all, line)
			} else {
				all[next] = line
				next = (next + 1) % limit
				wrapped = true
			}
		}
	}
	if wrapped {
		ordered := make([]RunSessionLine, 0, limit)
		ordered = append(ordered, all[next:]...)
		ordered = append(ordered, all[:next]...)
		all = ordered
	}
	if err := sc.Err(); err != nil {
		return replay, err
	}
	replay.Lines = all
	if len(all) > 0 {
		replay.EarliestSeq = all[0].Seq
	}
	if lastSeq > replay.ThroughSeq {
		replay.ThroughSeq = lastSeq
	}
	if replay.EarliestSeq > 0 && since < replay.EarliestSeq-1 {
		replay.ReplayGap = true
	}
	return replay, nil
}

// ReadLines preserves the service's existing slice API for internal callers.
func (h *RunSessionHub) ReadLines(sessionID string, since int64, limit int) ([]RunSessionLine, error) {
	replay, err := h.ReadReplay(sessionID, since, limit)
	return replay.Lines, err
}

// LineCount reports how many lines a session produced; used for the badge on
// the run bar tab before the user opens it.
func (h *RunSessionHub) LineCount(sessionID string) int64 {
	h.mu.Lock()
	n := h.seqs[sessionID]
	h.mu.Unlock()
	if n > 0 {
		return n
	}
	lines, _ := h.ReadLines(sessionID, 0, 1)
	if len(lines) == 0 {
		return 0
	}
	return lines[len(lines)-1].Seq
}

// StartSession registers a session as live so subscribers can attach before the
// first line arrives.
func (h *RunSessionHub) StartSession(sessionID string) {
	if !runSessionIDPattern.MatchString(sessionID) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.live[sessionID]; !ok {
		h.live[sessionID] = map[chan RunSessionLine]struct{}{}
	}
	delete(h.closing, sessionID)
	h.observers[sessionID] = struct{}{}
	if _, ok := h.seqs[sessionID]; !ok {
		h.seqs[sessionID] = 0
	}
}

// note injects a system line (phase transitions, exit codes) into the stream so
// the run bar shows our own progress interleaved with the game's output.
func (h *RunSessionHub) note(sessionID, text string) {
	h.Append(sessionID, RunSessionLine{
		At:     time.Now().UnixMilli(),
		Stream: "system",
		Level:  "INFO",
		Text:   text,
	})
}
