package resourcefs_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
)

type isolatedReader struct {
	scope string
	query resourcefs.Query
	calls int
}

func TestReadViewPreservesNonGameHostFilters(t *testing.T) {
	reader := &isolatedReader{}
	view, err := resourcefs.NewView("documents", reader)
	if err != nil {
		t.Fatal(err)
	}
	query := resourcefs.Query{Limit: 12, Sort: "author", Order: "recent", Seek: "last", WithTotal: true, FilterMode: "or", Filters: []resourcefs.Filter{{Field: "author", Text: "Ada", Aliases: []string{"A. Lovelace"}}, {Field: "review_status", Text: "approved"}}}
	page, err := view.Query(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if reader.scope != "documents" || !reflect.DeepEqual(reader.query, query) || reader.calls != 1 {
		t.Fatal("generic view interpreted domain predicates", reader)
	}
	if page.PreviousCursor != "previous" || page.Total == nil || *page.Total != 21 {
		t.Fatal("host navigation was dropped", page)
	}
}

func (r *isolatedReader) Query(ctx context.Context, scope string, q resourcefs.Query) (resourcefs.Page, error) {
	r.scope = scope
	r.query = q
	r.calls++
	total := int64(21)
	return resourcefs.Page{Generation: "v1", PreviousCursor: "previous", Total: &total, Resources: []resourcefs.Resource{{ID: "note", Name: "Note"}}}, ctx.Err()
}

func TestReadViewNeedsNoFileRootJournalOrParser(t *testing.T) {
	reader := &isolatedReader{}
	view, err := resourcefs.NewView("notes", reader)
	if err != nil {
		t.Fatal(err)
	}
	page, err := view.Query(context.Background(), resourcefs.Query{Text: "Note"})
	if err != nil || reader.scope != "notes" || reader.query.Limit != 60 || page.Generation != "v1" {
		t.Fatal(page, reader, err)
	}
	if _, err = view.ReadDefinition(context.Background(), "v1", "note"); !errors.Is(err, resourcefs.ErrNotReady) {
		t.Fatal(err)
	}
	for _, q := range []resourcefs.Query{{Limit: -1}, {Limit: 201}} {
		if _, err = view.Query(context.Background(), q); !errors.Is(err, resourcefs.ErrPath) {
			t.Fatal(err)
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = view.Query(canceled, resourcefs.Query{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if reader.calls != 1 {
		t.Fatal("invalid requests reached the index", reader.calls)
	}
}
