package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type workbenchRequest struct {
	Method, Path, Body string
	Headers            map[string]string
}

// Drive the compiled UI without opening a development server or listening socket.
func runWorkbenchPipe(t *testing.T, ctx context.Context, router http.Handler, script, pack string, after func(workbenchRequest, *httptest.ResponseRecorder, time.Time)) {
	t.Helper()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(ctx, "node", "../../../web3/tests/"+script, pack)
	cmd.Stderr = os.Stderr
	from, err := cmd.StdoutPipe()
	check(err)
	to, err := cmd.StdinPipe()
	check(err)
	check(cmd.Start())
	defer func() {
		_ = to.Close()
		if cmd.ProcessState == nil {
			cancel()
			_ = cmd.Wait()
		}
	}()
	requests, responses := json.NewDecoder(from), json.NewEncoder(to)
	for {
		var req workbenchRequest
		err = requests.Decode(&req)
		if err == io.EOF {
			break
		}
		check(err)
		r := httptest.NewRequest(req.Method, req.Path, strings.NewReader(req.Body))
		r.Host = "localhost"
		for k, v := range req.Headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		at := time.Now()
		router.ServeHTTP(w, r)
		if w.Code >= 400 {
			t.Log(req.Method, req.Path, w.Code, w.Body.String())
		}
		after(req, w, at)
		check(responses.Encode(map[string]any{"status": w.Code, "body": w.Body.Bytes(), "type": w.Header().Get("Content-Type")}))
	}
	check(cmd.Wait())
}
