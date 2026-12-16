package run

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type task struct {
	order   models.Order
	before  uuid.UUID
	profile models.ChatProfile
	created bool
}

type lane struct {
	said  []task
	again []uuid.UUID
}

type lanes struct {
	mu    sync.Mutex
	open  map[int64]*lane
	quiet chan struct{}
}

func (l *lanes) enter(chatID int64, put func(*lane)) (first bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	current, busy := l.open[chatID]
	if !busy {
		if len(l.open) == 0 {
			l.open, l.quiet = map[int64]*lane{}, make(chan struct{})
		}
		current = &lane{}
		l.open[chatID] = current
	}
	put(current)
	return !busy
}

func (l *lanes) said(chatID int64, t task) bool {
	return l.enter(chatID, func(to *lane) { to.said = append(to.said, t) })
}

func (l *lanes) again(chatID int64, order uuid.UUID) bool {
	return l.enter(chatID, func(to *lane) { to.again = append(to.again, order) })
}

func (l *lanes) next(chatID int64) (said []task, again uuid.UUID, more bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	current := l.open[chatID]
	switch {
	case len(current.said) > 0:
		said, current.said = current.said, nil
		return said, uuid.Nil, true
	case len(current.again) > 0:
		again, current.again = current.again[0], current.again[1:]
		return nil, again, true
	}
	delete(l.open, chatID)
	if len(l.open) == 0 {
		close(l.quiet)
	}
	return nil, uuid.Nil, false
}

func (l *lanes) interrupted(chatID int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	current, busy := l.open[chatID]
	return busy && len(current.said) > 0
}

func (l *lanes) wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		busy, quiet := len(l.open) > 0, l.quiet
		l.mu.Unlock()
		if !busy {
			return nil
		}
		select {
		case <-quiet:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (s *Service) converse(chatID int64) {
	s.start()
	for {
		said, again, more := s.lanes.next(chatID)
		if !more {
			return
		}
		if len(said) > 0 {
			s.take(s.life, chatID, said)
		} else {
			s.resume(s.life, chatID, again)
		}
	}
}
