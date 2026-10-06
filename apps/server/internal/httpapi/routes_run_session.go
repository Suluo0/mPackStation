package httpapi

// routes_run_session.go exposes run sessions (B3): what the game is doing right
// now, and everything it printed. Three shapes:
//
//	GET /api/run-sessions                 list recent sessions (optionally by pack)
//	GET /api/run-sessions/{id}            one session's state
//	GET /api/run-sessions/{id}/log        replay output (NDJSON lines, ?since=<seq>)
//	GET /api/run-sessions/{id}/stream     SSE push of new lines (B2)

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"mpackstation/internal/service"
)

func registerRunSessionRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/run-sessions", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		// 顺带把「上一进程留下的 running 会话」收敛掉，否则运行栏会一直显示一个
		// 早就死掉的会话在跑。
		_ = app.StaleRunSessions(r.Context(), r.URL.Query().Get("packId"))
		sessions, err := app.ListRunSessions(r.Context(), r.URL.Query().Get("packId"), limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
	})

	mux.HandleFunc("GET /api/run-sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		st, err := app.GetRunSession(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, st)
	})

	mux.HandleFunc("GET /api/run-sessions/{id}/log", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		lines, err := app.RunSessionLines(r.Context(), r.PathValue("id"), since, limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"lines": lines})
	})

	// B2 的流式通道：全仓此前没有任何流式端点，这是第一个。
	// 客户端断了（r.Context().Done()）就退订，不留悬挂的 channel。
	mux.HandleFunc("GET /api/run-sessions/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := app.GetRunSession(r.Context(), id); err != nil {
			writeError(w, r, err)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			apiError(w, r, http.StatusInternalServerError, "streaming_unsupported", "this response writer cannot flush")
			return
		}
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		send := func(event string, payload any) bool {
			body, err := json.Marshal(payload)
			if err != nil {
				return false
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, body); err != nil {
				return false
			}
			flusher.Flush()
			return true
		}

		// 先补历史，再订阅增量：中间就算漏了一行也不会出现空洞，因为 Append 的
		// 序号是全局递增的，这里只发比已发序号更大的行。
		if lines, err := app.RunSessionLines(r.Context(), id, since, 2000); err == nil {
			for _, ln := range lines {
				if !send("line", ln) {
					return
				}
				since = ln.Seq
			}
		}

		ch, cancel := app.RunSessions().Subscribe(id)
		defer cancel()

		for {
			select {
			case <-r.Context().Done():
				return
			case ln, open := <-ch:
				if !open {
					// 会话结束：把最终状态推一次，前端据此把「运行中」切成「已结束」。
					if st, err := app.GetRunSession(r.Context(), id); err == nil {
						_ = send("end", st)
					}
					return
				}
				if ln.Seq <= since {
					continue
				}
				since = ln.Seq
				if !send("line", ln) {
					return
				}
			}
		}
	})
}
