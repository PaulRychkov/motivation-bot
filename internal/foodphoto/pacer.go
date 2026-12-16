package foodphoto

import (
	"context"
	"sync"
	"time"
)

type Priority int

const (
	Live Priority = iota
	Background
	Bench
)

type waiter struct {
	priority Priority
	order    uint64
	ready    chan struct{}
	granted  bool
}

type Pacer struct {
	limit  int
	window time.Duration

	mu     sync.Mutex
	starts []time.Time
	queue  []*waiter
	count  uint64
	timer  *time.Timer
}

func NewPacer(limit int, window time.Duration) *Pacer {
	return &Pacer{limit: max(1, limit), window: window}
}

func (p *Pacer) Queued() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queue)
}

func (p *Pacer) Busy(priority Priority) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for len(p.starts) > 0 && !p.starts[0].Add(p.window).After(now) {
		p.starts = p.starts[1:]
	}
	if len(p.starts) >= p.limit {
		return true
	}
	for _, q := range p.queue {
		if q.priority <= priority {
			return true
		}
	}
	return false
}

func (p *Pacer) Wait(ctx context.Context, priority Priority) error {
	p.mu.Lock()
	w := &waiter{priority: priority, order: p.count, ready: make(chan struct{})}
	p.count++
	p.queue = append(p.queue, w)
	p.grantLocked()
	p.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		p.mu.Lock()
		defer p.mu.Unlock()
		if w.granted {
			return nil
		}
		for i, q := range p.queue {
			if q == w {
				p.queue = append(p.queue[:i], p.queue[i+1:]...)
				break
			}
		}
		return ctx.Err()
	}
}

func (p *Pacer) grantLocked() {
	now := time.Now()
	for len(p.starts) > 0 && !p.starts[0].Add(p.window).After(now) {
		p.starts = p.starts[1:]
	}
	for len(p.queue) > 0 && len(p.starts) < p.limit {
		best := 0
		for i, q := range p.queue {
			if q.priority < p.queue[best].priority || (q.priority == p.queue[best].priority && q.order < p.queue[best].order) {
				best = i
			}
		}
		w := p.queue[best]
		p.queue = append(p.queue[:best], p.queue[best+1:]...)
		w.granted = true
		p.starts = append(p.starts, now)
		close(w.ready)
	}
	if len(p.queue) > 0 && p.timer == nil && len(p.starts) > 0 {
		p.timer = time.AfterFunc(p.starts[0].Add(p.window).Sub(now), p.wake)
	}
}

func (p *Pacer) wake() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.timer = nil
	p.grantLocked()
}
