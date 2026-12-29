package brand

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

func packedPage() string {
	return strings.Replace(zorvexPage(), "</body>", "<p>Масса нетто: 380 г</p></body>", 1)
}

func piecesReply(pages ...pageClaim) string {
	b, _ := json.Marshal(map[string]any{"pages": pages})
	return string(b)
}

func countedQuery() Query {
	q := zorvexQuery()
	q.Message = "съел 3 штуки сухариков зорвекс лосось сыр"
	q.Counted = true
	return q
}

func searchingPieces(product, pieces string) *fakeLLM {
	return &fakeLLM{answer: func(req openrouter.ChatRequest, _ int) (string, error) {
		if strings.Contains(req.Messages[0].Content, "сколько весит одна штука") {
			return pieces, nil
		}
		return product, nil
	}}
}

func TestPiecesCountedWithoutAPieceWeightAreLookedUp(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://"+siteA+"/zorvex").with("pack_g", 380)})
	pieces := piecesReply(
		pageClaim{"url": "http://" + siteB + "/zorvex", "title": "Зорвекс", "piece_g": 64, "quote": "штука 64 г"},
		pageClaim{"url": "http://" + siteC + "/zorvex", "title": "Зорвекс", "pieces": 6, "pack_g": 380, "quote": "в упаковке 6 шт"},
	)
	w := newWorld(t, searchingPieces(product, pieces))
	w.site.serveHTML(siteA+"/zorvex", packedPage())
	w.site.serveHTML(siteB+"/zorvex", "<html><body><h1>Сухарики зорвекс лосось сыр</h1><p>Порции: упаковка 380 г, штука 64 г</p></body></html>")
	w.site.serveHTML(siteC+"/zorvex", "<html><body><h1>Зорвекс лосось и сыр</h1><p>Масса 380 г, в упаковке 6 шт.</p></body></html>")
	q := countedQuery()

	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.PackGrams != 380 || math.Abs(food.PieceGrams-64) > 1 {
		t.Fatalf("the weight of a piece comes from the pages: pack %v, piece %v", food.PackGrams, food.PieceGrams)
	}
	if stored, _ := w.store.row(q.Key()); stored.PieceGrams != food.PieceGrams || len(stored.Sources) != 3 {
		t.Fatalf("the piece is remembered with its pages: %+v", stored)
	}
	calls := w.llm.calls()
	if again, _, _ := w.finder.Find(context.Background(), q); again.PieceGrams != food.PieceGrams || w.llm.calls() != calls {
		t.Fatalf("the remembered piece is searched again: %d calls, piece %v", w.llm.calls(), again.PieceGrams)
	}
}

func TestAPieceWeightNotPrintedByPiecesIsNotTaken(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://"+siteA+"/zorvex").with("pack_g", 380)})
	pieces := piecesReply(pageClaim{"url": "http://" + siteB + "/zorvex", "title": "Зорвекс", "piece_g": 95, "quote": "одна булочка 95 г"})
	w := newWorld(t, searchingPieces(product, pieces))
	w.site.serveHTML(siteA+"/zorvex", packedPage())
	w.site.serveHTML(siteB+"/zorvex", "<html><body><h1>Зорвекс</h1><p>Рейтинг 95 из 100</p><p>Отзывов много, пишут про упаковки и цены, ничего о весе.</p></body></html>")

	food, ok, err := w.finder.Find(context.Background(), countedQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.PieceGrams != 0 {
		t.Fatalf("a number that is not a piece weight was taken: %v", food.PieceGrams)
	}
}

func TestAPackOfOneIsNotSplitByTheBoxItIsSoldIn(t *testing.T) {
	const box = "Батончик 30 г х 5 шт. в коробке 150 г"
	counted := func(v float64) number { return number{Set: true, Value: v} }
	for name, c := range map[string]struct {
		claim claim
		pack  float64
		want  float64
	}{
		"the bar is the pack": {claim: claim{PieceGrams: counted(30), Pieces: counted(5)}, pack: 30, want: 30},
		"the box divided":     {claim: claim{Pieces: counted(5), PackGrams: counted(150)}, pack: 30, want: 30},
		"above the pack":      {claim: claim{Pieces: counted(5), PackGrams: counted(150)}, pack: 20},
		"no weight of a box":  {claim: claim{Pieces: counted(5)}, pack: 30},
		"a box nobody prints": {claim: claim{Pieces: counted(5), PackGrams: counted(200)}, pack: 200},
	} {
		if got := c.claim.pieceWithin(box, c.pack); got != c.want {
			t.Errorf("%s: a piece of %v g, want %v", name, got, c.want)
		}
	}
}

func TestNothingIsLookedUpWhenPavelDidNotCount(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://"+siteA+"/zorvex").with("pack_g", 380)})
	w := newWorld(t, searchingPieces(product, piecesReply()))
	w.site.serveHTML(siteA+"/zorvex", packedPage())
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if w.llm.calls() != 1 {
		t.Fatalf("a piece was searched without a count: %d calls", w.llm.calls())
	}
}

func searchingWeight(product, weight string) *fakeLLM {
	return &fakeLLM{answer: func(req openrouter.ChatRequest, _ int) (string, error) {
		if strings.Contains(req.Messages[0].Content, "сколько весит продукт") {
			return weight, nil
		}
		return product, nil
	}}
}

func TestAProductWithoutAPrintedWeightIsLookedUpOnceMore(t *testing.T) {
	product := replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})
	bar := pageClaim{"url": "http://" + siteB + "/zorvex", "title": "Зорвекс 32 г", "pack_g": 32, "quote": "Зорвекс 32 г"}
	box := pageClaim{"url": "http://" + siteC + "/zorvex", "title": "Зорвекс 30 г х 5 шт", "piece_g": 30, "pack_g": 150, "pieces": 5, "quote": "30 г х 5 шт"}
	for name, c := range map[string]struct {
		counted     bool
		pages       []pageClaim
		pack, piece float64
	}{
		"counted pieces":           {counted: true, pages: []pageClaim{bar, box}, piece: 30},
		"a pack":                   {pages: []pageClaim{bar}, pack: 32},
		"a counted pack":           {counted: true, pages: []pageClaim{bar}, pack: 32},
		"a weight nobody printed":  {counted: true, pages: []pageClaim{bar.with("pack_g", 55)}},
		"the hundred of the label": {counted: true, pages: []pageClaim{bar.with("pack_g", 454)}},
	} {
		w := newWorld(t, searchingWeight(product, piecesReply(c.pages...)))
		w.site.serveHTML(siteA+"/zorvex", zorvexPage())
		w.site.serveHTML(siteB+"/zorvex", "<html><body><h1>Сухарики зорвекс лосось сыр 32 г</h1><p>454 ккал</p></body></html>")
		w.site.serveHTML(siteC+"/zorvex", "<html><body><h1>Зорвекс лосось и сыр 30 г х 5 шт.</h1></body></html>")
		q := zorvexQuery()
		q.Unweighed, q.Counted = true, c.counted
		food, ok, err := w.finder.Find(context.Background(), q)
		if err != nil || !ok || food.PackGrams != c.pack || food.PieceGrams != c.piece {
			t.Errorf("%s: ok=%v err=%v pack %v piece %v", name, ok, err, food.PackGrams, food.PieceGrams)
		}
		if w.llm.calls() != 2 {
			t.Errorf("%s: %d requests", name, w.llm.calls())
		}
	}
}

func TestAWeightHeNamedIsNotLookedUp(t *testing.T) {
	w := newWorld(t, searchingWeight(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), piecesReply()))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok || w.llm.calls() != 1 {
		t.Fatalf("ok=%v err=%v, %d requests", ok, err, w.llm.calls())
	}
}

func TestTheKeyAndNameFollowPavelsWordsNotTheGuessedBrand(t *testing.T) {
	guessed := Query{Brand: "Crembo", Said: "кремобон", Product: "кремобон", Message: "кремобон 3 штуки"}
	right := Query{Brand: "Сдобная особа", Said: "Кремобон", Product: "кремобон", Message: "Кремобон 3 штуки"}
	if guessed.Key() != right.Key() {
		t.Fatalf("a wrong brand guess makes another product: %q vs %q", guessed.Key(), right.Key())
	}
	if name := productName(guessed); strings.Contains(name, "Crembo") {
		t.Fatalf("the guessed brand got into the name: %q", name)
	}
}
