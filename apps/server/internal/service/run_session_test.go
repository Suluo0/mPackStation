package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestRunSessionHubRejectsPathLikeSessionIDs(t *testing.T) {
	h := NewRunSessionHub(t.TempDir())
	for _, id := range []string{"../outside", "..\\outside", "", "a/b"} {
		if _, err := h.ReadReplay(id, 0, 10); !errors.Is(err, ErrInvalidRunSessionID) {
			t.Errorf("ReadReplay(%q) error = %v, want ErrInvalidRunSessionID", id, err)
		}
	}
}

func TestRunSessionHub_AppendSubscribeCloseAreSerialized(t *testing.T) {
	h := NewRunSessionHub(t.TempDir())
	h.StartSession("race")
	ch, unsubscribe := h.Subscribe("race")
	for i := 0; i < 20; i++ {
		h.Append("race", RunSessionLine{Stream: "system", Text: "primed"})
	}
	for i := 0; i < 20; i++ {
		if got := <-ch; got.Seq != int64(i+1) {
			t.Fatalf("primed subscriber got seq %d at index %d", got.Seq, i)
		}
	}
	var wg sync.WaitGroup
	firstAppends := make(chan struct{}, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				h.Append("race", RunSessionLine{Stream: "system", Text: "line"})
				if j == 0 {
					firstAppends <- struct{}{}
				}
				sub, unsubscribe := h.Subscribe("race")
				unsubscribe()
				_ = sub
			}
		}()
	}
	for i := 0; i < 8; i++ {
		<-firstAppends
	}
	h.CloseSession("race")
	wg.Wait()
	unsubscribe()
	if h.IsLive("race") {
		t.Fatal("closed session still reported live")
	}
	lines, err := h.ReadLines("race", 0, 2000)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(lines); i++ {
		if lines[i].Seq <= lines[i-1].Seq {
			t.Fatalf("persisted sequence is not increasing: %d then %d", lines[i-1].Seq, lines[i].Seq)
		}
	}
}

func TestRunSessionHub_ReadLinesRetainsOnlyRequestedWindow(t *testing.T) {
	h := NewRunSessionHub(t.TempDir())
	h.StartSession("window")
	for i := 0; i < 5000; i++ {
		h.Append("window", RunSessionLine{Stream: "system", Text: "line"})
	}
	lines, err := h.ReadLines("window", 0, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 7 || lines[0].Seq != 4994 || lines[6].Seq != 5000 {
		t.Fatalf("window = %d lines (%v..%v), want seq 4994..5000", len(lines), firstSeq(lines), lastSeq(lines))
	}
	replay, err := h.ReadReplay("window", 0, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.ReplayGap || replay.EarliestSeq != 4994 || replay.ThroughSeq != 5000 {
		t.Fatalf("replay metadata = gap:%v earliest:%d through:%d", replay.ReplayGap, replay.EarliestSeq, replay.ThroughSeq)
	}
}

func TestRunSessionHub_ReadReplayKeepsLineAtExactTailBoundary(t *testing.T) {
	h := NewRunSessionHub(t.TempDir())
	first, _ := json.Marshal(RunSessionLine{Seq: 1, Stream: "system", Text: "prefix"})
	prefix := append(first, '\n')
	record, _ := json.Marshal(RunSessionLine{Seq: 2, Stream: "system", Text: "tail"})
	record = append(record, '\n')
	suffix := bytes.Repeat(record, int(maxRunSessionReadBytes)/len(record))
	suffix = append(suffix, bytes.Repeat([]byte{'\n'}, int(maxRunSessionReadBytes)-len(suffix))...)
	contents := append(prefix, suffix...)
	if err := os.WriteFile(filepath.Join(h.dir, "boundary.ndjson"), contents, 0o644); err != nil {
		t.Fatal(err)
	}
	replay, err := h.ReadReplay("boundary", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(replay.Lines) != 1 || replay.Lines[0].Seq != 2 {
		t.Fatalf("boundary replay = %v, want the first whole line at seq 2", replay.Lines)
	}
}

func firstSeq(lines []RunSessionLine) int64 {
	if len(lines) == 0 {
		return 0
	}
	return lines[0].Seq
}

func lastSeq(lines []RunSessionLine) int64 {
	if len(lines) == 0 {
		return 0
	}
	return lines[len(lines)-1].Seq
}
