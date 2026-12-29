package brand

import (
	"context"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func sized(q Query, size string) Query {
	q.Product += " " + size
	q.Sizes, q.Resizing = []string{size}, []string{size}
	return q
}

func TestTheSameFoodInOtherWordsIsNotSearchedAgain(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	first := sized(Query{Brand: "Zorvex", Said: "зорвекс", Product: "сухарики с сыром", Message: "сухарики зорвекс"}, "маленькие")
	again := Query{Brand: "Zorvex", Said: "зорвекса", Product: "сыром сухарики 100 г", Message: "опять сухарики из зорвекса"}
	for _, q := range []Query{first, again} {
		if _, ok, err := w.finder.Find(context.Background(), q); ok || err != nil {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	}
	if w.llm.calls() != 2 {
		t.Fatalf("the same food in other words was searched again: %d requests", w.llm.calls())
	}
	other := Query{Brand: "Zorvex", Said: "зорвекс", Product: "сухарики с беконом", Message: "сухарики зорвекс"}
	if _, _, err := w.finder.Find(context.Background(), other); err != nil || w.llm.calls() != 4 {
		t.Fatalf("another food was not searched: %d requests, %v", w.llm.calls(), err)
	}
	fat := func(share string) string {
		return Query{Brand: "Zorvex", Said: "зорвекс", Product: "молоко " + share}.Key()
	}
	if fat("3,2%") == fat("1,5%") {
		t.Error("the fat of milk was taken for a size")
	}
}

func TestAPageFoundForAnotherSizeGivesItsCompositionOnly(t *testing.T) {
	w := newWorld(t, failing(errGatewayDown))
	small := sized(zorvexQuery(), "маленькая")
	w.store.rows[small.Key()] = models.BrandFood{Key: small.Key(), Brand: "Zorvex", Kcal: 410, PackGrams: 100, Serving: small.serving(), Source: "http://example.test/x", FoundAt: w.clock.Now()}
	if food, ok, err := w.finder.Find(context.Background(), small); err != nil || !ok || food.PackGrams != 100 {
		t.Fatalf("the same size: %+v ok=%v err=%v", food, ok, err)
	}
	large := sized(zorvexQuery(), "большая")
	large.Unweighed = true
	food, ok, err := w.finder.Find(context.Background(), large)
	if err != nil || !ok || food.Kcal != 410 || food.PackGrams != 0 {
		t.Fatalf("another size: %+v ok=%v err=%v", food, ok, err)
	}
	if w.llm.calls() != 0 {
		t.Fatalf("a remembered page was searched again: %d requests", w.llm.calls())
	}
}

func TestAWeightNotFoundIsNotSearchedForAgain(t *testing.T) {
	w := newWorld(t, searchingWeight(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), piecesReply()))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	q := zorvexQuery()
	q.Unweighed = true
	for range 2 {
		if _, ok, err := w.finder.Find(context.Background(), q); err != nil || !ok {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
	}
	if w.llm.calls() != 2 {
		t.Fatalf("a weight that is not printed was searched again: %d requests", w.llm.calls())
	}
}

func TestAMissIsSearchedAgainWhenHeAsks(t *testing.T) {
	printed := false
	w := newWorld(t, &fakeLLM{answer: func(openrouter.ChatRequest, int) (string, error) {
		if printed {
			return replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), nil
		}
		return replyWith(nil), nil
	}})
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	q := zorvexQuery()
	if _, ok, err := w.finder.Find(context.Background(), q); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	printed, q.Fresh = true, true
	if food, ok, err := w.finder.Find(context.Background(), q); err != nil || !ok || !near(food.Kcal, 452) {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestASearchHeAskedForDoesNotLoseTheFoundPage(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	q := zorvexQuery()
	w.store.rows[q.Key()] = models.BrandFood{Key: q.Key(), Brand: "Zorvex", Kcal: 410, Source: "http://example.test/x", FoundAt: w.clock.Now()}
	q.Fresh = true
	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok || food.Kcal != 410 || w.llm.calls() == 0 {
		t.Fatalf("food=%+v ok=%v err=%v calls=%d", food, ok, err, w.llm.calls())
	}
	if row, _ := w.store.row(q.Key()); row.Missing {
		t.Errorf("the found page was forgotten: %+v", row)
	}
}
