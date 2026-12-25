package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	pageCheckEvery  = 3 * time.Second
	pageSleepGap    = 30 * time.Second
	pageStuckAfter  = 90 * time.Second
	pageBrokenAfter = 30 * time.Second
	pageWaitMax     = 10 * time.Minute
	pageAskedKept   = 12
	pageDocument    = "/"
	pageProbe       = `(function(){var a=window.go&&window.go.main&&window.go.main.App,r=document.getElementById("root");if(a&&a.PageSeen)a.PageSeen(document.readyState,r?r.childElementCount:-1)})()`
)

type pageWatch struct {
	mu       sync.Mutex
	born     time.Time
	progress time.Time
	loaded   time.Time
	checked  time.Time
	drawn    bool
	reloads  int
	asked    []string
	answer   string
}

func newPageWatch(now time.Time) *pageWatch {
	return &pageWatch{born: now, progress: now, checked: now}
}

func (p *pageWatch) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.request(time.Now(), r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func (p *pageWatch) request(at time.Time, path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if path == pageDocument {
		p.born, p.loaded, p.drawn, p.asked, p.answer = at, time.Time{}, false, nil, ""
	}
	p.progress = at
	if len(p.asked) < pageAskedKept {
		p.asked = append(p.asked, fmt.Sprintf("%s@%s", path, at.Sub(p.born).Round(100*time.Millisecond)))
	}
}

func (p *pageWatch) documentLoaded(at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.loaded, p.progress, p.drawn = at, at, false
}

func (p *pageWatch) seen(at time.Time, state string, elements int) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.answer = fmt.Sprintf("%s, %d elements", state, elements)
	if p.drawn || elements <= 0 {
		return "", false
	}
	report := p.reportLocked(at)
	p.drawn, p.reloads = true, 0
	return report, true
}

func (p *pageWatch) isDrawn() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.drawn
}

func (p *pageWatch) due(now time.Time) (string, int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now.Sub(p.checked) > pageSleepGap {
		p.progress = now
		if !p.loaded.IsZero() {
			p.loaded = now
		}
	}
	p.checked = now
	if p.drawn {
		return "", 0, false
	}
	since, patience := p.progress, pageStuckAfter
	if !p.loaded.IsZero() {
		since, patience = p.loaded, pageBrokenAfter
	}
	if now.Sub(since) < min(patience<<min(p.reloads, 6), pageWaitMax) {
		return "", 0, false
	}
	report := p.reportLocked(now)
	p.reloads++
	p.progress, p.loaded, p.answer = now, time.Time{}, ""
	return report, p.reloads, true
}

func (p *pageWatch) reportLocked(now time.Time) string {
	answer := p.answer
	if answer == "" {
		answer = "none"
	}
	loaded := "no"
	if !p.loaded.IsZero() {
		loaded = p.loaded.Sub(p.born).Round(10 * time.Millisecond).String()
	}
	return fmt.Sprintf("after=%s document_loaded=%s page_answer=%q reloads=%d asked=[%s]",
		now.Sub(p.born).Round(100*time.Millisecond), loaded, answer, p.reloads, strings.Join(p.asked, " "))
}

func (p *pageWatch) watch(ctx context.Context, every time.Duration, probe func(), reload func(report string)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if report, _, stuck := p.due(time.Now()); stuck {
			reload(report)
		} else if !p.isDrawn() {
			probe()
		}
	}
}
