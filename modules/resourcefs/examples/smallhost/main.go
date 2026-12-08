// This example is deliberately non-Minecraft and uses volatile demonstration
// storage. It is not a production backend or a persistence fallback.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type noteParser struct{}

func (noteParser) Version() string           { return "notes-v1" }
func (noteParser) Supports(name string) bool { return strings.HasSuffix(name, ".json") }
func (noteParser) Parse(ctx context.Context, f resourcefs.File, body []byte) ([]resourcefs.ParsedResource, error) {
	var note struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(body, &note); err != nil {
		return nil, err
	}
	return []resourcefs.ParsedResource{{Resource: resourcefs.Resource{ID: f.Path, Kind: "note", Name: note.Title}, Definition: body}}, ctx.Err()
}

type memory struct {
	ops        map[string]resourcefs.OperationRecord
	versions   map[string]string
	resources  map[string][]resourcefs.Resource
	generation int
}

func newMemory() *memory {
	return &memory{ops: map[string]resourcefs.OperationRecord{}, versions: map[string]string{}, resources: map[string][]resourcefs.Resource{}}
}
func (m *memory) Operation(ctx context.Context, scope, id string) (resourcefs.OperationRecord, bool, error) {
	r, ok := m.ops[scope+"/"+id]
	return r, ok, ctx.Err()
}
func (m *memory) Prepare(ctx context.Context, scope string, op resourcefs.WriteOperation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + op.ID
	if old, ok := m.ops[key]; ok {
		if old.Operation.Path != op.Path || old.Operation.Before != op.Before || old.Operation.After != op.After {
			return resourcefs.ErrConflict
		}
		return nil
	}
	m.ops[key] = resourcefs.OperationRecord{Operation: op}
	return nil
}
func (m *memory) Complete(ctx context.Context, scope string, op resourcefs.WriteOperation, f resourcefs.File) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + op.ID
	r, ok := m.ops[key]
	if !ok || r.Operation.After != f.Revision {
		return resourcefs.ErrConflict
	}
	r.Complete = true
	m.ops[key] = r
	m.versions[scope+"/"+f.Path] = f.Revision
	return nil
}
func (m *memory) Pending(ctx context.Context, scope string) ([]resourcefs.WriteOperation, error) {
	var out []resourcefs.WriteOperation
	for key, r := range m.ops {
		if strings.HasPrefix(key, scope+"/") && !r.Complete {
			out = append(out, r.Operation)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, ctx.Err()
}
func (m *memory) PublishFile(ctx context.Context, scope string, f resourcefs.File, parser string, resources []resourcefs.ParsedResource) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key := scope + "/" + f.Path
	if current := m.versions[key]; current != "" && current != f.Revision {
		return resourcefs.ErrConflict
	}
	summaries := make([]resourcefs.Resource, len(resources))
	for i := range resources {
		summaries[i] = resources[i].Resource
	}
	m.resources[key] = summaries
	m.generation++
	return nil
}
func (m *memory) Query(ctx context.Context, scope string, q resourcefs.Query) (resourcefs.Page, error) {
	if err := ctx.Err(); err != nil {
		return resourcefs.Page{}, err
	}
	if m.generation == 0 {
		return resourcefs.Page{}, resourcefs.ErrNotReady
	}
	generation := fmt.Sprint(m.generation)
	if q.Generation != "" && q.Generation != generation {
		return resourcefs.Page{}, resourcefs.ErrConflict
	}
	// The tiny example rejects cursors rather than pretending to implement the
	// production indexed pagination contract.
	if q.Cursor != "" {
		return resourcefs.Page{}, resourcefs.ErrUnsupported
	}
	var out []resourcefs.Resource
	for key, rows := range m.resources {
		if !strings.HasPrefix(key, scope+"/") {
			continue
		}
		for _, r := range rows {
			if (q.Kind == "" || q.Kind == r.Kind) && strings.Contains(strings.ToLower(r.Name), strings.ToLower(q.Text)) {
				out = append(out, r)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > q.Limit {
		return resourcefs.Page{}, resourcefs.ErrTooLarge
	}
	return resourcefs.Page{Resources: out, Generation: generation}, nil
}

func run(directory string) error {
	ctx := context.Background()
	root, err := resourcefs.OpenRoot(directory, resourcefs.Options{Writable: true, MaxFileBytes: 4096})
	if err != nil {
		return err
	}
	project, err := resourcefs.NewProject("notes", root, newMemory(), noteParser{})
	if err != nil {
		_ = root.Close()
		return err
	}
	defer project.Close()
	_, err = project.Save(ctx, "create-note", "resourcefs-demo.json", "", []byte(`{"title":"A searchable note"}`))
	if err != nil {
		return err
	}
	if err = project.IndexFile(ctx, "resourcefs-demo.json"); err != nil {
		return err
	}
	page, err := project.Query(ctx, resourcefs.Query{Kind: "note", Text: "searchable"})
	if err != nil {
		return err
	}
	if len(page.Resources) != 1 {
		return errors.New("note not found")
	}
	fmt.Println(page.Resources[0].Name)
	return nil
}
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: smallhost <existing empty test directory>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
