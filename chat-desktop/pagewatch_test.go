package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func checkPageUntil(p *pageWatch, from time.Time, after time.Duration) (time.Duration, string, bool) {
	for d := pageCheckEvery; d <= after; d += pageCheckEvery {
		if report, _, stuck := p.due(from.Add(d)); stuck {
			return d, report, true
		}
	}
	return 0, "", false
}

func TestDrawnPageIsNeverReloaded(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	if _, first := p.seen(t0.Add(time.Second), "complete", 1); !first {
		t.Fatal("the first drawing must be reported")
	}
	if _, first := p.seen(t0.Add(2*time.Second), "complete", 1); first {
		t.Fatal("the drawing is reported once")
	}
	if at, report, stuck := checkPageUntil(p, t0, time.Hour); stuck {
		t.Fatalf("reloaded after %s: %s", at, report)
	}
}

func TestSilentPageIsReloadedWithGrowingPatience(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	at, report, stuck := checkPageUntil(p, t0, time.Hour)
	if !stuck || at != pageStuckAfter {
		t.Fatalf("first reload after %s, want %s", at, pageStuckAfter)
	}
	if !strings.Contains(report, "document_loaded=no") || !strings.Contains(report, `page_answer="none"`) {
		t.Fatalf("report %s", report)
	}
	again, _, stuck := checkPageUntil(p, t0.Add(at), time.Hour)
	if !stuck || again != 2*pageStuckAfter {
		t.Fatalf("second reload after %s, want %s", again, 2*pageStuckAfter)
	}
	last := t0.Add(at + again)
	for range 8 {
		wait, _, stuck := checkPageUntil(p, last, time.Hour)
		if !stuck || wait > pageWaitMax {
			t.Fatalf("patience %s must stay within %s", wait, pageWaitMax)
		}
		last = last.Add(wait)
	}
}

func TestSlowButMovingPageIsNotReloaded(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	for i, path := range []string{"/assets/index.js", "/assets/index.css", "/assets/font.woff2", "/favicon.ico"} {
		from := t0.Add(time.Duration(i) * (pageStuckAfter - pageCheckEvery))
		if at, report, stuck := checkPageUntil(p, from, pageStuckAfter-pageCheckEvery); stuck {
			t.Fatalf("reloaded %s after request %d: %s", at, i, report)
		}
		p.request(from.Add(pageStuckAfter-pageCheckEvery), path)
	}
}

func TestLoadedButEmptyPageIsReloadedSooner(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	p.documentLoaded(t0)
	p.seen(t0.Add(time.Second), "complete", 0)
	at, report, stuck := checkPageUntil(p, t0, time.Hour)
	if !stuck || at != pageBrokenAfter {
		t.Fatalf("reload after %s, want %s", at, pageBrokenAfter)
	}
	if !strings.Contains(report, "document_loaded=0s") || !strings.Contains(report, "complete, 0 elements") {
		t.Fatalf("report %s", report)
	}
}

func TestPageThatBrokeAfterDrawingIsWatchedAgain(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	p.seen(t0.Add(time.Second), "complete", 1)
	p.due(t0.Add(time.Hour))
	p.documentLoaded(t0.Add(time.Hour))
	at, _, stuck := checkPageUntil(p, t0.Add(time.Hour), time.Hour)
	if !stuck || at != pageBrokenAfter {
		t.Fatalf("an error page must be reloaded after %s, got %s", pageBrokenAfter, at)
	}
}

func TestSleepDoesNotCountAsSilence(t *testing.T) {
	t0 := time.Now()
	p := newPageWatch(t0)
	p.request(t0, pageDocument)
	p.due(t0.Add(pageCheckEvery))
	woke := t0.Add(8 * time.Hour)
	if _, _, stuck := p.due(woke); stuck {
		t.Fatal("the sleep of the laptop must not reload the page")
	}
	if at, _, stuck := checkPageUntil(p, woke, time.Hour); !stuck || at != pageStuckAfter {
		t.Fatalf("after the wake the page gets its full time, reloaded after %s", at)
	}
}

func TestAssetRequestsAreCountedAndPassedOn(t *testing.T) {
	p := newPageWatch(time.Now())
	passed := 0
	h := p.middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { passed++ }))
	for _, path := range []string{pageDocument, "/assets/index.js"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	report, _ := p.seen(time.Now(), "complete", 1)
	if passed != 2 || !strings.Contains(report, "/assets/index.js@") {
		t.Fatalf("passed %d, report %s", passed, report)
	}
}

func TestWatchAsksThePageUntilItIsDrawn(t *testing.T) {
	p := newPageWatch(time.Now())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	asked := 0
	p.watch(ctx, time.Millisecond, func() {
		asked++
		if asked == 3 {
			p.seen(time.Now(), "complete", 1)
			cancel()
		}
	}, func(report string) { t.Fatalf("reloaded: %s", report) })
	if asked != 3 || !p.isDrawn() {
		t.Fatalf("asked %d times, drawn %t", asked, p.isDrawn())
	}
}
