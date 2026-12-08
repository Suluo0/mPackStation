package resourcefs

import "context"

// IndexReader queries published views without opening or scanning a file root.
type IndexReader interface {
	Query(context.Context, string, Query) (Page, error)
}

// Definition contains one requested version's body, separate from summaries.
type Definition struct {
	Resource   Resource
	Generation string
	Body       []byte
	Stale      bool
	Origin     string // Host-defined provenance of the returned bytes.
}

// DefinitionReader supplies a body for a key within an explicit published view.
type DefinitionReader interface {
	ReadDefinition(context.Context, string, string, string) (Definition, error)
}

// View binds a reusable read-only index adapter to an explicit host scope. It
// owns no root/worker/database; the host owns the adapter's lifetime.
type View struct {
	scope string
	index IndexReader
}

// NewView starts no work and does not require a writable file journal.
func NewView(scope string, index IndexReader) (*View, error) {
	if scope == "" || index == nil {
		return nil, ErrPath
	}
	return &View{scope: scope, index: index}, nil
}

// Query reads a bounded page without invoking parsers or file access.
func (v *View) Query(ctx context.Context, q Query) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	if q.Limit == 0 {
		q.Limit = 60
	}
	if q.Limit < 1 || q.Limit > 200 {
		return Page{}, ErrPath
	}
	return v.index.Query(ctx, v.scope, q)
}

// ReadDefinition reads one explicitly selected key and generation. An adapter
// without body access returns ErrNotReady rather than silently loading a file.
func (v *View) ReadDefinition(ctx context.Context, generation, key string) (Definition, error) {
	if err := ctx.Err(); err != nil {
		return Definition{}, err
	}
	if generation == "" || key == "" {
		return Definition{}, ErrPath
	}
	reader, ok := v.index.(DefinitionReader)
	if !ok {
		return Definition{}, ErrNotReady
	}
	return reader.ReadDefinition(ctx, v.scope, generation, key)
}
