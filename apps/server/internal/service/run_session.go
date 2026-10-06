package service

import (
	"bufio"
	"encoding/json"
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
	ID           string `json:"id"`
	PackID       string `json:"packId"`
	MinecraftDir string `json:"minecraftDir"`
	VersionID    string `json:"versionId"`
	PID          int    `json:"pid"`
	Status       string `json:"status"` // starting|running|exited|failed
	StartedAt    int64  `json:"startedAt"`
	EndedAt      *int64 `json:"endedAt"`
	ExitCode     *int   `json:"exitCode"`
	Error        string `json:"error"`
	LineCount    int64  `json:"lineCount"`
}

var mcLevelPattern = regexp.MustCompile(`\[[^\]]*/([A-Za-z]+)\]`)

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
	mu      sync.Mutex
	dir     string
	seqs    map[string]int64
	live    map[string]map[chan RunSessionLine]struct{}
	closing map[string]struct{}
}

// NewRunSessionHub creates the hub and its log directory.
func NewRunSessionHub(dataDir string) *RunSessionHub {
	dir := filepath.Join(dataDir, "run-sessions")
	_ = os.MkdirAll(dir, 0o755)
	return &RunSessionHub{
		dir:     dir,
		seqs:    map[string]int64{},
		live:    map[string]map[chan RunSessionLine]struct{}{},
		closing: map[string]struct{}{},
	}
}

func (h *RunSessionHub) path(sessionID string) string {
	return filepath.Join(h.dir, sessionID+".ndjson")
}

// Append writes one line to the session log and pushes it to subscribers.
// Seq is assigned under the hub lock so the file and the stream never disagree.
func (h *RunSessionHub) Append(sessionID string, line RunSessionLine) {
	h.mu.Lock()
	h.seqs[sessionID]++
	line.Seq = h.seqs[sessionID]
	subs := h.live[sessionID]
	h.mu.Unlock()

	if f, err := os.OpenFile(h.path(sessionID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		enc := json.NewEncoder(f)
		_ = enc.Encode(line)
		_ = f.Close()
	} else {
		slog.Warn("run session append failed", "session", sessionID, "error", err)
	}

	for ch := range subs {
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
	h.mu.Lock()
	if _, done := h.closing[sessionID]; done {
		h.mu.Unlock()
		close(ch)
		return ch, func() {}
	}
	if h.live[sessionID] == nil {
		h.live[sessionID] = map[chan RunSessionLine]struct{}{}
	}
	h.live[sessionID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.live[sessionID], ch)
		h.mu.Unlock()
	}
}

// CloseSession drops subscribers after the session ends.
func (h *RunSessionHub) CloseSession(sessionID string) {
	h.mu.Lock()
	subs := h.live[sessionID]
	delete(h.live, sessionID)
	h.closing[sessionID] = struct{}{}
	h.mu.Unlock()
	for ch := range subs {
		close(ch)
	}
}

// ReadLines replays the log file, optionally after a sequence number, so a
// client that reconnects (or just opened the run bar) gets the whole session.
func (h *RunSessionHub) ReadLines(sessionID string, since int64, limit int) ([]RunSessionLine, error) {
	f, err := os.Open(h.path(sessionID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	if limit <= 0 {
		limit = 2000
	}
	all := make([]RunSessionLine, 0, 256)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var line RunSessionLine
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			continue
		}
		if line.Seq > since {
			all = append(all, line)
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all, sc.Err()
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
	lines, _ := h.ReadLines(sessionID, 0, 0)
	return int64(len(lines))
}

// StartSession registers a session as live so subscribers can attach before the
// first line arrives.
func (h *RunSessionHub) StartSession(sessionID string) {
	h.mu.Lock()
	if _, ok := h.live[sessionID]; !ok {
		h.live[sessionID] = map[chan RunSessionLine]struct{}{}
	}
	delete(h.closing, sessionID)
	if _, ok := h.seqs[sessionID]; !ok {
		h.seqs[sessionID] = 0
	}
	h.mu.Unlock()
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
