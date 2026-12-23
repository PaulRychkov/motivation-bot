package brand

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

type timeoutFailure struct{}

func (timeoutFailure) Error() string   { return "i/o timeout" }
func (timeoutFailure) Timeout() bool   { return true }
func (timeoutFailure) Temporary() bool { return true }

type viaFunction func(*http.Request) (*http.Response, error)

func (f viaFunction) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func twoAgreeingClaims() []pageClaim {
	other := goodClaim("http://"+siteB+"/zorvex").with("kcal", 460).with("protein", 12).with("fat", 21).with("carbs", 54).
		with("quote", "На 100 г: белки 12 г, жиры 21 г, углеводы 54 г, 460 ккал")
	return []pageClaim{goodClaim("http://" + siteA + "/zorvex"), other}
}

func TestPagesThatWereNotFetchedAreNotSources(t *testing.T) {
	for _, status := range []int{403, 404, 410, 451} {
		w := newWorld(t, answering(replyWith(twoAgreeingClaims())))
		w.site.serveStatus(siteA+"/zorvex", status, "")
		w.site.serveStatus(siteB+"/zorvex", status, "")
		food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
		if ok || err != nil || !food.Missing {
			t.Errorf("status %d: two hosts that were never read became a source: %+v ok=%v err=%v", status, food, ok, err)
		}
		if row, kept := w.store.row(zorvexQuery().Key()); !kept || !row.Missing {
			t.Errorf("status %d: a definite refusal was not remembered as missing: %+v", status, row)
		}
	}
}

func TestAPageThatCouldNotBeReachedIsNotCachedAsMissing(t *testing.T) {
	for _, status := range []int{202, 408, 429, 500, 502, 503, 504} {
		w := newWorld(t, answering(replyWith(twoAgreeingClaims())))
		w.site.serveStatus(siteA+"/zorvex", status, "")
		w.site.serveStatus(siteB+"/zorvex", status, "")
		q := zorvexQuery()
		food, ok, err := w.finder.Find(context.Background(), q)
		if ok || !errors.Is(err, errPagesUnreachable) || food.Missing {
			t.Errorf("status %d: ok=%v err=%v food=%+v", status, ok, err, food)
		}
		if row, kept := w.store.row(q.Key()); kept {
			t.Errorf("status %d: a transient failure was remembered: %+v", status, row)
		}
		w.site.serveHTML(siteA+"/zorvex", pageWithoutNumbers)
		w.site.serveHTML(siteB+"/zorvex", pageWithoutNumbers)
		if _, ok, err := w.finder.Find(context.Background(), q); err != nil || !ok {
			t.Errorf("status %d: the retry after the pages came back: ok=%v err=%v", status, ok, err)
		}
	}
}

func TestATimeoutOnAPageIsNotCachedAsMissing(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.finder.HTTP = &http.Client{Transport: viaFunction(func(*http.Request) (*http.Response, error) { return nil, timeoutFailure{} })}
	q := zorvexQuery()
	if _, ok, err := w.finder.Find(context.Background(), q); ok || !errors.Is(err, errPagesUnreachable) {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if _, kept := w.store.row(q.Key()); kept {
		t.Fatal("a timeout was remembered as a missing product")
	}
}

func TestAnUnreachablePageDoesNotSpoilAConfirmedOne(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex"), goodClaim("http://" + siteB + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	w.site.serveStatus(siteB+"/zorvex", 503, "")
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || len(food.Sources) != 1 || food.Source != "http://"+siteA+"/zorvex" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if row, kept := w.store.row(zorvexQuery().Key()); !kept || row.Missing {
		t.Errorf("the finding was not remembered: %+v", row)
	}
}

func TestOnlyDefiniteFailuresAreCountedAsAbsence(t *testing.T) {
	for _, c := range []struct {
		err       error
		transient bool
	}{
		{pageStatusError{code: 404}, false},
		{pageStatusError{code: 403}, false},
		{pageStatusError{code: 429}, true},
		{pageStatusError{code: 503}, true},
		{ErrPrivateAddress, false},
		{errBadScheme, false},
		{errNotHTML, false},
		{errTooManyRedirects, false},
		{context.DeadlineExceeded, true},
		{timeoutFailure{}, true},
	} {
		if got := transientFetch(c.err); got != c.transient {
			t.Errorf("%v: transient=%v, want %v", c.err, got, c.transient)
		}
	}
}

func TestAnUnfinishedSecondSearchKeepsTheAnswerOfTheFirst(t *testing.T) {
	llm := &fakeLLM{answer: func(_ openrouter.ChatRequest, call int) (string, error) {
		if call > 1 {
			return "", context.DeadlineExceeded
		}
		return replyWith(nil), nil
	}}
	w := newWorld(t, llm)
	q := zorvexQuery()
	food, ok, err := w.finder.Find(context.Background(), q)
	if ok || err != nil || !food.Missing || llm.calls() != 2 {
		t.Errorf("ok=%v err=%v food=%+v calls=%d", ok, err, food, llm.calls())
	}
	if row, kept := w.store.row(q.Key()); !kept || !row.Missing {
		t.Errorf("the product will be searched again in a minute: %+v, kept %v", row, kept)
	}
}
