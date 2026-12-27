package pace

import (
	"context"
	"sync"
	"time"
)

type Pacer struct {
	limit  int
	window time.Duration

	mu     sync.Mutex
	starts []time.Time
}

func New(limit int, window time.Duration) *Pacer {
	return &Pacer{limit: max(1, limit), window: window}
}

func (p *Pacer) take() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for len(p.starts) > 0 && !p.starts[0].Add(p.window).After(now) {
		p.starts = p.starts[1:]
	}
	if len(p.starts) < p.limit {
		p.starts = append(p.starts, now)
		return 0
	}
	return p.starts[0].Add(p.window).Sub(now)
}

func (p *Pacer) Wait(ctx context.Context) error {
	for {
		left := p.take()
		if left <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(left):
		}
	}
}
