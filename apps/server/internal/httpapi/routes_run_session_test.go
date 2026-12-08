package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mpackstation/internal/service"
	"mpackstation/internal/store"
)

func TestRunSessionLogIncludesReplayMetadata(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	session, err := app.StartRunSession(context.Background(), "pack", t.TempDir(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	app.RunSessions().Append(session.ID, service.RunSessionLine{At: time.Now().UnixMilli(), Stream: "stdout", Level: "INFO", Text: "first"})
	router := NewRouterWithServices(Services{API: app}, "test")
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/run-sessions/"+session.ID+"/log?since=0", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	for _, field := range []string{`"lines":[`, `"replayGap":false`, `"earliestSeq":1`, `"nextSeq":1`, `"throughSeq":1`} {
		if !strings.Contains(response.Body.String(), field) {
			t.Errorf("log response missing %s: %s", field, response.Body.String())
		}
	}
}

func TestRunSessionLogRequiresExistingSession(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "missing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/run-sessions/absent-session/log", nil)
	NewRouterWithServices(Services{API: service.New(db)}, "test").ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing run-session log status = %d, body=%s", response.Code, response.Body.String())
	}
}

func TestRunSessionStreamSubscribesBeforeReplay(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "stream.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	session, err := app.StartRunSession(context.Background(), "pack", t.TempDir(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	app.RunSessions().Append(session.ID, service.RunSessionLine{At: time.Now().UnixMilli(), Stream: "stdout", Level: "INFO", Text: "first"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	response := &appendDuringReplayWriter{ResponseRecorder: httptest.NewRecorder(), appendLine: func() {
		app.RunSessions().Append(session.ID, service.RunSessionLine{At: time.Now().UnixMilli(), Stream: "stdout", Level: "INFO", Text: "second"})
	}, cancel: cancel}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/run-sessions/"+session.ID+"/stream?since=0", nil).WithContext(ctx)
	router := NewRouterWithServices(Services{API: app}, "test")
	done := make(chan struct{})
	go func() { router.ServeHTTP(response, request); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("stream did not stop after the client disconnected")
	}
	body := response.Body.String()
	if !strings.Contains(body, `"text":"first"`) || !strings.Contains(body, `"text":"second"`) {
		t.Fatalf("stream lost an append during replay/subscription handoff: %s", body)
	}
}

func TestRunSessionStreamResumesFromLastEventID(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "resume.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := service.New(db)
	session, err := app.StartRunSession(context.Background(), "pack", t.TempDir(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	app.RunSessions().Append(session.ID, service.RunSessionLine{At: time.Now().UnixMilli(), Stream: "stdout", Level: "INFO", Text: "first"})
	app.RunSessions().Append(session.ID, service.RunSessionLine{At: time.Now().UnixMilli(), Stream: "stdout", Level: "INFO", Text: "second"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	response := &cancelOnBodyWriter{ResponseRecorder: httptest.NewRecorder(), needle: `"text":"second"`, cancel: cancel}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/run-sessions/"+session.ID+"/stream?since=0", nil).WithContext(ctx)
	request.Header.Set("Last-Event-ID", "1")
	router := NewRouterWithServices(Services{API: app}, "test")
	done := make(chan struct{})
	go func() { router.ServeHTTP(response, request); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("stream did not stop after disconnect")
	}
	body := response.Body.String()
	if strings.Contains(body, `"text":"first"`) || !strings.Contains(body, "id: 2\nevent: line") || !strings.Contains(body, `"text":"second"`) {
		t.Fatalf("Last-Event-ID resume did not deliver only the next line: %s", body)
	}
}

type cancelOnBodyWriter struct {
	*httptest.ResponseRecorder
	needle string
	cancel context.CancelFunc
}

func (w *cancelOnBodyWriter) Flush() {
	w.ResponseRecorder.Flush()
	if strings.Contains(w.Body.String(), w.needle) {
		w.cancel()
	}
}

type appendDuringReplayWriter struct {
	*httptest.ResponseRecorder
	appendLine func()
	cancel     context.CancelFunc
	appendOnce sync.Once
	cancelOnce sync.Once
}

func (w *appendDuringReplayWriter) Flush() {
	w.ResponseRecorder.Flush()
	body := w.Body.String()
	if strings.Contains(body, `"text":"first"`) {
		w.appendOnce.Do(w.appendLine)
	}
	if strings.Contains(body, `"text":"second"`) {
		w.cancelOnce.Do(w.cancel)
	}
}
