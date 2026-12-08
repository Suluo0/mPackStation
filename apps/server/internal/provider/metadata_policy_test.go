package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type metadataFixtureTransport func(*http.Request) (*http.Response, error)

func (f metadataFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newMetadataFixture(t *testing.T, name Name, f metadataFixtureTransport) *HTTPAdapter {
	t.Helper()
	adapter, err := NewHTTPAdapterWithPolicy(name, "https://metadata.invalid", "fixture", &http.Client{Transport: f}, URLPolicy{AllowPrivateNetworks: true, AllowedHosts: []string{"metadata.invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	return adapter
}

func fixtureMetadataResponse(status int, header http.Header) *http.Response {
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(`{"id":"p","title":"Metadata"}`))}
}

func TestMetadataRetryCooldownAndCachePolicy(t *testing.T) {
	ctx := context.Background()
	for _, name := range []Name{Modrinth, CurseForge} {
		t.Run(string(name), func(t *testing.T) {
			calls := 0
			a := newMetadataFixture(t, name, func(req *http.Request) (*http.Response, error) {
				calls++
				if req.URL.Path == "/too-long" {
					return fixtureMetadataResponse(429, http.Header{"Retry-After": {"120"}}), nil
				}
				if calls == 1 {
					return fixtureMetadataResponse(429, http.Header{"Retry-After": {"0"}}), nil
				}
				if req.URL.Path == "/no-store" {
					return fixtureMetadataResponse(200, http.Header{"Cache-Control": {"no-store"}}), nil
				}
				return fixtureMetadataResponse(200, nil), nil
			})
			var body map[string]string
			for i := 0; i < 2; i++ {
				if err := a.call(ctx, http.MethodGet, "/read", nil, &body); err != nil || body["id"] != "p" {
					t.Fatalf("metadata call %d: %#v %v", i, body, err)
				}
			}
			if calls != 2 {
				t.Fatalf("initial request must retry once, then serve cache, got %d upstream calls", calls)
			}
			if err := a.call(FreshMetadata(ctx), http.MethodGet, "/read", nil, &body); err != nil || calls != 3 {
				t.Fatalf("live call reused cached data: %d %v", calls, err)
			}
			for i := 0; i < 2; i++ {
				if err := a.call(ctx, http.MethodGet, "/no-store", nil, &body); err != nil {
					t.Fatal(err)
				}
			}
			if calls != 5 {
				t.Fatalf("no-store response was reused: %d", calls)
			}
			for i := 0; i < 2; i++ {
				if err := a.call(ctx, http.MethodGet, "/too-long", nil, &body); !errors.Is(err, ErrRateLimited) {
					t.Fatal(err)
				}
			}
			if calls != 6 {
				t.Fatalf("ignored provider cooldown: %d calls", calls)
			}
		})
	}
}

func TestMetadataBodyConcurrencyIsBoundedAndQueueCanCancel(t *testing.T) {
	var count atomic.Int64
	started := make(chan struct{}, 5)
	release := make(chan struct{})
	a := newMetadataFixture(t, Modrinth, func(req *http.Request) (*http.Response, error) {
		count.Add(1)
		started <- struct{}{}
		select {
		case <-release:
			return fixtureMetadataResponse(200, nil), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})
	results := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { results <- a.call(FreshMetadata(context.Background()), http.MethodGet, "/active", nil, nil) }()
	}
	defer close(release)
	for i := 0; i < 4; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("could not fill request budget")
		}
	}
	wait, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	if err := a.call(wait, http.MethodGet, "/waiting", nil, nil); !errors.Is(err, context.DeadlineExceeded) || count.Load() != 4 {
		t.Fatalf("queued request exceeded its deadline or concurrency budget: calls=%d err=%v", count.Load(), err)
	}
}

func TestMetadataCircuitSuppressesCallsAfterRepeatedFailures(t *testing.T) {
	calls := 0
	a := newMetadataFixture(t, Modrinth, func(*http.Request) (*http.Response, error) {
		calls++
		return fixtureMetadataResponse(503, nil), nil
	})
	for i := 0; i < 7; i++ {
		if err := a.call(context.Background(), http.MethodGet, "/failure", nil, nil); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	if calls != 5 {
		t.Fatalf("open circuit issued %d upstream calls", calls)
	}
}
