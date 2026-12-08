package httpapi

// routes_run_session.go exposes run sessions (B3): what the game is doing right
// now, and everything it printed. Three shapes:
//
//	GET /api/run-sessions                 list recent sessions (optionally by pack)
//	GET /api/run-sessions/{id}            one session's state
//	GET /api/run-sessions/{id}/log        replay output (NDJSON lines, ?since=<seq>)
//	GET /api/run-sessions/{id}/stream     SSE push of new lines (B2)

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mpackstation/internal/service"
)

func registerRunSessionRoutes(mux *http.ServeMux, app *service.API) {
	mux.HandleFunc("GET /api/run-sessions", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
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

	for route, action := range map[string]func(context.Context, string) (service.RunSessionState, error){
		"POST /api/run-sessions/{id}/stop":           app.StopRunSession,
		"POST /api/run-sessions/{id}/confirm-closed": app.ConfirmRunSessionClosed,
	} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			state, err := action(r.Context(), r.PathValue("id"))
			if err != nil {
				writeError(w, r, err)
				return
			}
			WriteJSON(w, http.StatusOK, state)
		})
	}

	mux.HandleFunc("GET /api/run-sessions/{id}/log", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		replay, err := app.RunSessionReplay(r.Context(), r.PathValue("id"), since, limit)
		if err != nil {
			writeError(w, r, err)
			return
		}
		nextSeq := int64(0)
		if len(replay.Lines) > 0 {
			nextSeq = replay.Lines[len(replay.Lines)-1].Seq
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"lines": replay.Lines, "replayGap": replay.ReplayGap,
			"earliestSeq": replay.EarliestSeq, "nextSeq": nextSeq,
			"throughSeq": replay.ThroughSeq,
		})
	})

	// B2 的流式通道：全仓此前没有任何流式端点，这是第一个。
	// 客户端断了（r.Context().Done()）就退订，不留悬挂的 channel。
	mux.HandleFunc("GET /api/run-sessions/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		state, err := app.GetRunSession(r.Context(), id)
		if err != nil {
			writeError(w, r, err)
			return
		}
		ch, cancel := app.RunSessions().Subscribe(id)
		defer cancel()
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		if lastEventID := strings.TrimSpace(r.Header.Get("Last-Event-ID")); lastEventID != "" {
			if parsed, parseErr := strconv.ParseInt(lastEventID, 10, 64); parseErr == nil && parsed >= 0 {
				since = parsed
			}
		}
		replay, err := app.RunSessionReplay(r.Context(), id, since, 2000)
		if err != nil {
			writeError(w, r, err)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			apiError(w, r, http.StatusInternalServerError, "streaming_unsupported", "this response writer cannot flush")
			return
		}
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
		sendLine := func(line service.RunSessionLine) bool {
			body, err := json.Marshal(line)
			if err != nil {
				return false
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: line\ndata: %s\n\n", line.Seq, body); err != nil {
				return false
			}
			flusher.Flush()
			return true
		}

		deliver := func(snapshot service.RunSessionReplay) bool {
			if snapshot.ReplayGap && !send("replay-gap", map[string]any{"earliestSeq": snapshot.EarliestSeq, "throughSeq": snapshot.ThroughSeq}) {
				return false
			}
			for _, line := range snapshot.Lines {
				if line.Seq <= since || line.Seq > snapshot.ThroughSeq {
					continue
				}
				if !sendLine(line) {
					return false
				}
				since = line.Seq
			}
			return true
		}
		if !deliver(replay) {
			return
		}
		if !state.Observing {
			_ = send("end", state)
			return
		}

		reconcile := time.NewTicker(time.Second)
		defer reconcile.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-reconcile.C:
				// The live channel drops writes when a reader is slow. Periodic
				// watermark checks also recover a dropped final line when no later
				// append arrives to expose a sequence jump.
				if app.RunSessions().LineCount(id) > since {
					latest, err := app.RunSessionReplay(r.Context(), id, since, 2000)
					if err == nil && !deliver(latest) {
						return
					}
				}
			case ln, open := <-ch:
				if !open {
					// 通道关闭也可能紧跟在缓冲溢出之后，先用持久日志补齐可读尾部。
					if finalReplay, err := app.RunSessionReplay(r.Context(), id, since, 2000); err == nil {
						if !deliver(finalReplay) {
							return
						}
					}
					// 会话结束：把最终状态推一次，前端据此把「运行中」切成「已结束」。
					if st, err := app.GetRunSession(r.Context(), id); err == nil {
						_ = send("end", st)
					}
					return
				}
				if ln.Seq <= since {
					continue
				}
				if ln.Seq > since+1 {
					replay, err := app.RunSessionReplay(r.Context(), id, since, 2000)
					if err != nil {
						continue
					}
					if !deliver(replay) {
						return
					}
				}
				if ln.Seq <= since {
					continue
				}
				if ln.Seq > since+1 {
					if !send("replay-gap", map[string]any{"fromSeq": since + 1, "throughSeq": ln.Seq - 1}) {
						return
					}
				}
				since = ln.Seq
				if !sendLine(ln) {
					return
				}
			}
		}
	})
}
