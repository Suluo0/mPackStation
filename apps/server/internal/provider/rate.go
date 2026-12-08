package provider

import (
	"context"
	"sync"
	"time"
)

type metadataPacer struct {
	mu   sync.Mutex
	next time.Time
	gap  time.Duration
}

func newMetadataPacer(qps int) *metadataPacer {
	return &metadataPacer{gap: time.Second / time.Duration(qps)}
}

func (p *metadataPacer) wait(ctx context.Context) error {
	for {
		p.mu.Lock()
		if err := ctx.Err(); err != nil {
			p.mu.Unlock()
			return err
		}
		now := time.Now()
		delay := p.next.Sub(now)
		if delay <= 0 {
			p.next = now.Add(p.gap)
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
