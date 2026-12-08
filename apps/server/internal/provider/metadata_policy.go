package provider

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	metadataCacheTTL      = 30 * time.Second
	metadataCacheEntries  = 64
	metadataCacheMaxBytes = 8 << 20
	metadataCacheMaxEntry = 512 << 10
	metadataRetryBudget   = 3 * time.Second
)

type metadataFreshOnlyKey struct{}

// FreshMetadata bypasses the response cache for provider checks that must
// observe upstream state, such as publication reconciliation or health.
func FreshMetadata(ctx context.Context) context.Context {
	return context.WithValue(ctx, metadataFreshOnlyKey{}, true)
}

type metadataPolicy struct {
	slots     chan struct{}
	mu        sync.Mutex
	entries   map[string]metadataCacheEntry
	bytes     int
	sequence  uint64
	retryAt   time.Time
	openUntil time.Time
	failures  int
}

type metadataCacheEntry struct {
	body    []byte
	until   time.Time
	touched uint64
}

func newMetadataPolicy() *metadataPolicy {
	return &metadataPolicy{
		slots:   make(chan struct{}, 4),
		entries: make(map[string]metadataCacheEntry),
	}
}

func (p *metadataPolicy) get(key string, now time.Time) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	entry, ok := p.entries[key]
	if !ok {
		return nil
	}
	if !now.Before(entry.until) {
		delete(p.entries, key)
		p.bytes -= len(entry.body)
		return nil
	}
	p.sequence++
	entry.touched = p.sequence
	p.entries[key] = entry
	return entry.body
}

func (p *metadataPolicy) put(key string, body []byte, until time.Time) {
	if len(body) > metadataCacheMaxEntry {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bytes -= len(p.entries[key].body)
	p.sequence++
	p.entries[key] = metadataCacheEntry{body: body, until: until, touched: p.sequence}
	p.bytes += len(body)
	for p.bytes > metadataCacheMaxBytes || len(p.entries) > metadataCacheEntries {
		var oldestKey string
		oldest := p.sequence
		for key, entry := range p.entries {
			if entry.touched < oldest {
				oldestKey, oldest = key, entry.touched
			}
		}
		p.bytes -= len(p.entries[oldestKey].body)
		delete(p.entries, oldestKey)
	}
}

func metadataFreshness(header http.Header) time.Duration {
	ttl := metadataCacheTTL
	for _, header := range header.Values("Cache-Control") {
		for _, directive := range strings.Split(header, ",") {
			name, value, _ := strings.Cut(strings.TrimSpace(directive), "=")
			switch strings.ToLower(name) {
			case "no-store", "no-cache":
				return 0
			case "max-age":
				seconds, err := strconv.ParseUint(strings.Trim(value, `"`), 10, 64)
				if err == nil && seconds < uint64(ttl/time.Second) {
					ttl = time.Duration(seconds) * time.Second
				}
			}
		}
	}
	return ttl
}

func retryAfter(header string, now time.Time) time.Time {
	if header == "" {
		return now.Add(250 * time.Millisecond)
	}
	if seconds, err := strconv.ParseUint(strings.TrimSpace(header), 10, 64); err == nil {
		return now.Add(time.Duration(min(seconds, 24*60*60)) * time.Second)
	}
	if retry, err := http.ParseTime(header); err == nil {
		return minTime(maxTime(now, retry), now.Add(24*time.Hour))
	}
	return now.Add(250 * time.Millisecond)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (p *metadataPolicy) setCooldown(until time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.retryAt = maxTime(p.retryAt, until)
}

func (p *metadataPolicy) blocked(now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now.Before(p.openUntil) {
		return ErrUnavailable
	}
	if now.Before(p.retryAt) {
		return ErrRateLimited
	}
	return nil
}

func (p *metadataPolicy) wait(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.mu.Lock()
		retryAt, openUntil := p.retryAt, p.openUntil
		p.mu.Unlock()
		now := time.Now()
		if now.Before(openUntil) {
			return ErrUnavailable
		}
		delay := retryAt.Sub(now)
		if delay <= 0 {
			return nil
		}
		if delay > metadataRetryBudget {
			return ErrRateLimited
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *metadataPolicy) noteResponse(ctx context.Context, status int, err error) {
	if errors.Is(err, context.Canceled) || ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil || status >= 500 {
		p.failures++
		if p.failures >= 5 {
			p.openUntil = time.Now().Add(10 * time.Second)
		}
		return
	}
	if status != http.StatusTooManyRequests {
		p.failures = 0
		p.openUntil = time.Time{}
	}
}
