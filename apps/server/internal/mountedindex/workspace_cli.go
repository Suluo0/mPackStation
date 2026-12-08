package mountedindex

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

type workspaceCommand struct {
	ID     any    `json:"id"`
	Op     string `json:"op"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Text   string `json:"text"`
	Kind   string `json:"kind"`
	Body   string `json:"body"`
	Limit  int    `json:"limit"`
}

// JSONL keeps the prototype usable without starting a second development
// server. The same workspace owns interactive requests and background work.
func runInteractive(manifest, cache string, input io.Reader, output io.Writer) error {
	if cache == "" {
		return errors.New("disposable demo cache required")
	}
	w, err := newWorkspace(manifest, filepath.Join(cache, "main.midx"))
	if err != nil {
		return err
	}
	defer w.Close()
	if err := w.StartBackground(); err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	if err := encoder.Encode(map[string]any{"event": "workspace_opened", "indexFile": filepath.Join(cache, "main.midx"), "stats": w.Stats(), "commands": []string{"sources", "list", "read", "preview", "index", "ensure", "start", "wait", "search", "edit", "revert", "refresh", "stats", "close"}}); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var cmd workspaceCommand
		if err := json.Unmarshal(scanner.Bytes(), &cmd); err != nil {
			if err := encoder.Encode(map[string]any{"ok": false, "error": err.Error()}); err != nil {
				return err
			}
			continue
		}
		if cmd.Op == "close" {
			return encoder.Encode(map[string]any{"id": cmd.ID, "ok": true, "result": "closed"})
		}
		ctx, cancel := context.WithTimeout(w.ctx, 60*time.Second)
		result, err := executeWorkspaceCommand(ctx, w, cmd)
		cancel()
		response := map[string]any{"id": cmd.ID, "ok": err == nil}
		if err != nil {
			response["error"] = err.Error()
		} else {
			response["result"] = result
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}
func executeWorkspaceCommand(ctx context.Context, w *workspace, cmd workspaceCommand) (any, error) {
	switch cmd.Op {
	case "sources":
		sources := []map[string]string{}
		for _, source := range w.order {
			sources = append(sources, map[string]string{"source": source, "file": filepath.Base(w.inputs[source].File)})
		}
		return sources, nil
	case "list":
		entries, err := w.List(ctx, cmd.Source, cmd.Path)
		if err != nil {
			return nil, err
		}
		return entries, w.Request(cmd.Source, 100)
	case "read", "preview":
		body, err := w.Read(ctx, cmd.Source, cmd.Path)
		if err != nil {
			return nil, err
		}
		if _, _, _, indexable := identity(cmd.Path); indexable {
			if err := w.RequestFile(cmd.Source, cmd.Path, 200); err != nil {
				return nil, err
			}
		}
		if cmd.Op == "preview" {
			return previewJSON(body), nil
		}
		h := sha256.Sum256(body)
		result := map[string]any{"source": cmd.Source, "path": cmd.Path, "bytes": len(body), "sha256": hex.EncodeToString(h[:])}
		if utf8.Valid(body) {
			result["text"] = string(body)
		} else {
			result["base64"] = body
		}
		return result, nil
	case "index":
		if cmd.Path != "" {
			if err := w.RequestFile(cmd.Source, cmd.Path, 200); err != nil {
				return nil, err
			}
		} else {
			if err := w.Request(cmd.Source, 100); err != nil {
				return nil, err
			}
		}
		return w.Stats(), nil
	case "ensure":
		var err error
		if cmd.Path != "" {
			err = w.EnsureFile(ctx, cmd.Source, cmd.Path, 200)
		} else {
			err = w.Ensure(ctx, cmd.Source, 100)
		}
		if err != nil {
			return nil, err
		}
		return w.Stats(), nil
	case "start":
		if err := w.StartBackground(); err != nil {
			return nil, err
		}
		return w.Stats(), nil
	case "wait":
		if err := w.WaitAll(ctx); err != nil {
			return nil, err
		}
		return w.Stats(), nil
	case "search":
		if cmd.Source != "" {
			if err := w.Request(cmd.Source, 100); err != nil {
				return nil, err
			}
		}
		return w.Search(cmd.Text, cmd.Kind, cmd.Source, cmd.Limit), nil
	case "edit":
		return w.SetBuffer(ctx, cmd.Source, cmd.Path, []byte(cmd.Body))
	case "revert":
		w.RevertBuffer(cmd.Source, cmd.Path)
		return w.Stats(), nil
	case "refresh":
		if err := w.Refresh(cmd.Source); err != nil {
			return nil, err
		}
		return w.Stats(), nil
	case "stats":
		return w.Stats(), nil
	default:
		return nil, errors.New("unknown workspace command")
	}
}

func dispatchWorkspaceMode(mode, manifest, cache string) (any, error) {
	if mode == "interactive" {
		return nil, runInteractive(manifest, cache, os.Stdin, os.Stdout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return runWorkspaceSmoke(ctx, manifest, cache, mode == "workspace-resume-smoke")
}
