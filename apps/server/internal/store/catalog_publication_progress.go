package store

import (
	"context"
	"time"
)

// CatalogPublicationProgress describes an internal completed publication phase.
// It exposes no resource bodies or file paths and does not change the API.
type CatalogPublicationProgress struct {
	Phase        string
	Elapsed      time.Duration
	Operations   int64
	Statements   int64
	Transactions int64
	WriteTime    time.Duration
	CommitTime   time.Duration
}

type catalogPublicationObserverKey struct{}

// ObserveCatalogPublication adds a lightweight observer to one invocation.
// The observer must return promptly; it is called outside write transactions.
func ObserveCatalogPublication(ctx context.Context, observer func(CatalogPublicationProgress)) context.Context {
	return context.WithValue(ctx, catalogPublicationObserverKey{}, observer)
}

func catalogPublicationTrace(ctx context.Context, writer *catalogBatchWriter) (func(string), func()) {
	observer, _ := ctx.Value(catalogPublicationObserverKey{}).(func(CatalogPublicationProgress))
	phase, started := "fingerprint", time.Now()
	previous := CatalogPublicationProgress{}
	complete := func() {
		if observer == nil {
			return
		}
		current := writer.metrics
		event := current
		event.Phase, event.Elapsed = phase, time.Since(started)
		event.Operations -= previous.Operations
		event.Statements -= previous.Statements
		event.Transactions -= previous.Transactions
		event.WriteTime -= previous.WriteTime
		event.CommitTime -= previous.CommitTime
		previous = current
		observer(event)
	}
	return func(next string) {
		complete()
		phase, started = next, time.Now()
	}, complete
}
