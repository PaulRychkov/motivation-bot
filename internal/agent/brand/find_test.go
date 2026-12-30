package brand

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.051 }

func TestOneConfirmedPageIsAcceptedAndRemembered(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	q := zorvexQuery()

	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.Key != q.Key() || food.Brand != "Zorvex" || food.Product != q.Product || food.Missing {
		t.Errorf("identity: %+v", food)
	}
	if !near(food.Kcal, 452) || !near(food.Protein, 12.5) || !near(food.Fat, 20) || !near(food.Carbs, 55) || !near(food.Fiber, 3) {
		t.Errorf("figures: %+v", food)
	}
	if food.Source != "http://"+siteA+"/zorvex" || len(food.Sources) != 1 || !food.FoundAt.Equal(w.clock.Now()) {
		t.Errorf("source: %+v", food)
	}
	stored, kept := w.store.row(q.Key())
	if !kept || stored.Kcal != food.Kcal || stored.Missing {
		t.Errorf("the finding was not remembered: %+v", stored)
	}
	if w.llm.calls() != 1 || w.site.hitsOn(siteA+"/zorvex") != 1 {
		t.Errorf("llm=%d page=%d", w.llm.calls(), w.site.hitsOn(siteA+"/zorvex"))
	}
}

func TestSecondCallIsServedFromTheCache(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	for i := 0; i < 3; i++ {
		if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok {
			t.Fatalf("call %d: ok=%v err=%v", i, ok, err)
		}
	}
	if w.llm.calls() != 1 {
		t.Fatalf("a remembered product was searched again: %d requests", w.llm.calls())
	}
}

func TestCacheHitMakesNoSearchAndNoPageRequest(t *testing.T) {
	w := newWorld(t, failing(errGatewayDown))
	q := zorvexQuery()
	w.store.rows[q.Key()] = models.BrandFood{Key: q.Key(), Brand: "Zorvex", Kcal: 410, Source: "http://example.test/x", FoundAt: w.clock.Now().Add(-179 * 24 * time.Hour)}
	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok || food.Kcal != 410 {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if w.llm.calls() != 0 || w.site.totalHits() != 0 {
		t.Fatalf("llm=%d pages=%d", w.llm.calls(), w.site.totalHits())
	}
}

func TestFoundRowExpiresAfterHalfAYear(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	q := zorvexQuery()
	w.store.rows[q.Key()] = models.BrandFood{Key: q.Key(), Kcal: 410, Source: "http://example.test/x", FoundAt: w.clock.Now().Add(-181 * 24 * time.Hour)}
	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok || !near(food.Kcal, 452) || w.llm.calls() != 1 {
		t.Fatalf("food=%+v ok=%v err=%v calls=%d", food, ok, err, w.llm.calls())
	}
}

func TestNothingFoundIsRememberedForAWeek(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	q := zorvexQuery()
	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || ok || !food.Missing {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if row, kept := w.store.row(q.Key()); !kept || !row.Missing {
		t.Fatalf("the empty result was not remembered: %+v", row)
	}
	w.clock.advance(6 * 24 * time.Hour)
	if _, ok, err := w.finder.Find(context.Background(), q); ok || err != nil || w.llm.calls() != 2 {
		t.Fatalf("within a week: ok=%v err=%v calls=%d", ok, err, w.llm.calls())
	}
	w.clock.advance(2 * 24 * time.Hour)
	if _, ok, err := w.finder.Find(context.Background(), q); ok || err != nil || w.llm.calls() != 4 {
		t.Fatalf("after a week: ok=%v err=%v calls=%d", ok, err, w.llm.calls())
	}
}

func TestPagePrintedPer50gIsNormalisedToPer100g(t *testing.T) {
	claim := goodClaim("http://"+siteA+"/zorvex").
		with("per_g", 50).with("kcal", 226).with("protein", "6,3").with("fat", 10).with("carbs", 27.5).with("fiber", 1.5).
		with("quote", "На 50 г: белки 6,3 г, жиры 10 г, углеводы 27,5 г, энергетическая ценность 226 ккал")
	w := newWorld(t, answering(replyWith([]pageClaim{claim})))
	w.site.serveHTML(siteA+"/zorvex", nutritionHTML("50", "226", "6,3", "10", "27,5"))
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !near(food.Kcal, 452) || !near(food.Protein, 12.6) || !near(food.Fat, 20) || !near(food.Carbs, 55) || !near(food.Fiber, 3) {
		t.Fatalf("per 100 g: %+v", food)
	}
}

func TestInventedNumbersAreRefusedWhenNeitherConfirmedNorSeconded(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{
		goodClaim("http://" + siteA + "/one"),
		goodClaim("http://" + siteA + "/two"),
	})))
	w.site.serveHTML(siteA+"/one", nutritionHTML("100", "380", "9", "14", "52"))
	w.site.serveHTML(siteA+"/two", "<html><body>Zorvex сухарики. Состав: пшеница, соль.</body></html>")
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || ok || !food.Missing {
		t.Fatalf("invented numbers were accepted: %+v ok=%v err=%v", food, ok, err)
	}
	if row, kept := w.store.row(zorvexQuery().Key()); !kept || !row.Missing {
		t.Fatalf("not remembered as missing: %+v", row)
	}
}

const pageWithoutNumbers = "<html><body><h1>Zorvex сухарики лосось и сыр</h1><p>Состав: пшеница, соль.</p></body></html>"

func TestTwoAgreeingHostsThatWereFetchedAreAccepted(t *testing.T) {
	other := goodClaim("http://"+siteB+"/zorvex").with("kcal", 460).with("protein", 12).with("fat", 21).with("carbs", 54).
		with("quote", "На 100 г: белки 12 г, жиры 21 г, углеводы 54 г, 460 ккал")
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex"), other})))
	w.site.serveHTML(siteA+"/zorvex", pageWithoutNumbers)
	w.site.serveHTML(siteB+"/zorvex", pageWithoutNumbers)
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !near(food.Kcal, 456) || !near(food.Protein, 12.3) || len(food.Sources) != 2 {
		t.Errorf("the median of the group was expected: %+v", food)
	}
	if food.Source != "http://"+siteA+"/zorvex" {
		t.Errorf("source %q", food.Source)
	}
}

func TestOneRefusingSiteAloneIsNotEnough(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveStatus(siteA+"/zorvex", 403, "")
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil || !food.Missing {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestTwoPagesOfOneSiteAreNotTwoHosts(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{
		goodClaim("http://" + siteA + "/one"), goodClaim("http://www." + siteA + "/two"),
	})))
	w.site.serveStatus(siteA+"/one", 403, "")
	w.site.serveStatus("www."+siteA+"/two", 403, "")
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestDisagreeingPagesFindNothing(t *testing.T) {
	other := goodClaim("http://"+siteB+"/zorvex").with("kcal", 330).with("protein", 8).with("fat", 12).with("carbs", 47).
		with("quote", "На 100 г: белки 8 г, жиры 12 г, углеводы 47 г, 330 ккал")
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex"), other})))
	w.site.serveStatus(siteA+"/zorvex", 403, "")
	w.site.serveStatus(siteB+"/zorvex", 403, "")
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil || !food.Missing {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestConfirmedPageBeatsALargerUnconfirmedGroup(t *testing.T) {
	lighter := func(address string) pageClaim {
		return goodClaim(address).with("kcal", 330).with("protein", 8).with("fat", 12).with("carbs", 47).
			with("quote", "На 100 г: белки 8 г, жиры 12 г, углеводы 47 г, 330 ккал")
	}
	w := newWorld(t, answering(replyWith([]pageClaim{
		lighter("http://" + siteB + "/zorvex"), lighter("http://" + siteC + "/zorvex"), goodClaim("http://" + siteA + "/zorvex"),
	})))
	w.site.serveStatus(siteB+"/zorvex", 403, "")
	w.site.serveStatus(siteC+"/zorvex", 403, "")
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || !near(food.Kcal, 452) || food.Source != "http://"+siteA+"/zorvex" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestSiblingFlavourIsReturnedAndMarkedInTheTitle(t *testing.T) {
	sibling := goodClaim("http://"+siteA+"/zorvex-onion").with("same_product", false).with("variant", true).with("title", "Zorvex сухарики лук")
	w := newWorld(t, answering(replyWith([]pageClaim{sibling})))
	w.site.serveHTML(siteA+"/zorvex-onion", zorvexPage())
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if want := "сухарики лосось сыр зорвекс (близкий вариант той же линейки: Zorvex сухарики лук)"; food.Title != want {
		t.Fatalf("title %q, want %q", food.Title, want)
	}
}

func TestExactPageIsPreferredOverASiblingFlavour(t *testing.T) {
	sibling := goodClaim("http://"+siteB+"/zorvex-onion").with("same_product", false).with("variant", true).with("kcal", 470).with("protein", 13).with("fat", 21).with("carbs", 56).
		with("quote", "На 100 г: белки 13 г, жиры 21 г, углеводы 56 г, 470 ккал")
	w := newWorld(t, answering(replyWith([]pageClaim{sibling, goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	w.site.serveHTML(siteB+"/zorvex-onion", nutritionHTML("100", "470", "13", "21", "56"))
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || !near(food.Kcal, 452) || food.Title != "Zorvex сухарики лосось и сыр" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestClaimsThatFailVerificationNeverReachThePages(t *testing.T) {
	for name, claim := range map[string]pageClaim{
		"another product":          goodClaim("http://"+siteA+"/p").with("same_product", false),
		"energy above the maximum": goodClaim("http://"+siteA+"/p").with("kcal", 1200),
		"energy disagrees":         goodClaim("http://"+siteA+"/p").with("kcal", 700),
		"energy given in kilojoules": goodClaim("http://"+siteA+"/p").with("kcal", 1890).with("quote",
			"На 100 г: белки 12,5 г, жиры 20 г, углеводы 55 г, 1890 кДж"),
		"quote without numbers":      goodClaim("http://"+siteA+"/p").with("quote", "вкусные сухарики"),
		"quote with energy only":     goodClaim("http://"+siteA+"/p").with("quote", "452 ккал"),
		"quote with another energy":  goodClaim("http://"+siteA+"/p").with("quote", "На 100 г: белки 12,5 г, жиры 20 г, углеводы 55 г, 389 ккал"),
		"no protein":                 goodClaim("http://"+siteA+"/p").with("protein", nil),
		"macros above a hundred":     goodClaim("http://"+siteA+"/p").with("protein", 80).with("fat", 60).with("carbs", 70),
		"unknown base":               goodClaim("http://"+siteA+"/p").with("per_g", 0),
		"base of a pallet":           goodClaim("http://"+siteA+"/p").with("per_g", 50000),
		"no address":                 goodClaim(""),
		"ftp address":                goodClaim("ftp://" + siteA + "/p"),
		"local file":                 goodClaim("file:///etc/passwd"),
		"address without a scheme":   goodClaim(siteA + "/p"),
		"negative macro":             goodClaim("http://"+siteA+"/p").with("fat", -20),
		"same_product given as text": goodClaim("http://"+siteA+"/p").with("same_product", "нет"),
	} {
		w := newWorld(t, answering(replyWith([]pageClaim{claim})))
		w.site.serveHTML(siteA+"/p", zorvexPage())
		food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
		if err != nil || ok || !food.Missing {
			t.Errorf("%s: food=%+v ok=%v err=%v", name, food, ok, err)
		}
		if w.site.totalHits() != 0 {
			t.Errorf("%s: a claim that fails verification was fetched", name)
		}
	}
}

func TestTheSourceIsThePageAboutTheBrand(t *testing.T) {
	const neighbour = "<html><head><title>Milkis</title></head><body><h1>Milkis</h1></body></html>"
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/milkis"), goodClaim("http://" + siteB + "/zorvex")})))
	w.site.serveHTML(siteA+"/milkis", neighbour)
	w.site.serveHTML(siteB+"/zorvex", pageWithoutNumbers)
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.Source != "http://"+siteB+"/zorvex" || len(food.Sources) != 2 || food.Sources[0] != food.Source {
		t.Errorf("the page about the brand was expected first: %+v", food)
	}
}

func TestPageWithoutTheBrandIsNotConfirmed(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", "<html><body><p>Сухарики. Пищевая ценность на 100 г</p><p>Белки 12,5 Жиры 20 Углеводы 55 ккал 452</p></body></html>")
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestAPageAboutAnotherProductIsNotConfirmed(t *testing.T) {
	const facts = "<p>Пищевая ценность на 100 г</p><p>Белки 12,5 Жиры 20 Углеводы 55 ккал 452</p>"
	for name, tc := range map[string]struct {
		path, body string
		ok         bool
	}{
		"the brand is only a neighbour in the shop": {"/other", "<html><head><title>Милкис дыня</title></head><body><h1>Напиток Милкис</h1>" + facts + "<p>С этим покупают: Zorvex сухарики</p></body></html>", false},
		"the brand is in the search words":          {"/search?q=zorvex", "<html><head><title>Поиск</title></head><body>" + facts + "</body></html>", false},
		"the brand is in the title":                 {"/one", "<html><head><title>Сухарики Zorvex</title></head><body><h1>Лосось и сыр</h1>" + facts + "</body></html>", true},
		"the brand is in the address":               {"/zorvex/salmon", "<html><head><title>Сухарики</title></head><body><h1>Лосось и сыр</h1>" + facts + "</body></html>", true},
	} {
		w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + tc.path)})))
		address, _, _ := strings.Cut(tc.path, "?")
		w.site.serveHTML(siteA+address, tc.body)
		if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok != tc.ok || err != nil {
			t.Errorf("%s: ok=%v err=%v", name, ok, err)
		}
	}
}

func TestNumbersInScriptsAreNotEvidence(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", `<html><body><h1>Zorvex</h1><script>var d={"kcal":452,"protein":12.5,"fat":20,"carbs":55,"base":100}</script><style>.a{width:452px}</style></body></html>`)
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestNumbersFarApartAreNotEvidence(t *testing.T) {
	filler := ""
	for i := 0; i < 400; i++ {
		filler += "<p>Сухарики пшеничные хрустящие</p>"
	}
	body := "<html><body><h1>Zorvex</h1><p>На 100 г ккал 452</p>" + filler + "<p>Белки 12,5 Жиры 20 Углеводы 55</p></body></html>"
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", body)
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestEntitiesCommasAndRoundedNumbersAreRead(t *testing.T) {
	claim := goodClaim("http://"+siteA+"/p").with("protein", 12.4).with("kcal", 451.6).with("carbs", "55,2").
		with("quote", "На 100 г: белки 12,4 г, жиры 20 г, углеводы 55,2 г, 451,6 ккал")
	body := `<html><body><h1>Zorvex</h1><p>Пищевая&nbsp;ценность на&nbsp;100&nbsp;г</p><ul><li>Белки:&nbsp;12</li><li>Жиры:&nbsp;20&nbsp;г</li><li>Углеводы:&nbsp;55&#44;2&nbsp;г</li><li>Калорийность:&nbsp;452&nbsp;ккал</li></ul></body></html>`
	w := newWorld(t, answering(replyWith([]pageClaim{claim})))
	w.site.serveHTML(siteA+"/p", body)
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || food.Source != "http://"+siteA+"/p" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if !near(food.Kcal, 451.6) || len(food.Sources) != 1 {
		t.Fatalf("the values of the claim were expected: %+v", food)
	}
}

func TestCyrillicPageInWindows1251IsRead(t *testing.T) {
	page := "<html><head><meta charset=windows-1251></head><body><h1>Зорвекс</h1><p>Пищевая ценность на 100 г</p><p>Белки 12,5 Жиры 20 Углеводы 55 ккал 452</p></body></html>"
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveRaw(siteA+"/p", sitePage{raw: toWindows1251(page), contentType: "text/html"})
	q := zorvexQuery()
	q.Brand = "Другой бренд"
	food, ok, err := w.finder.Find(context.Background(), q)
	if err != nil || !ok || food.Source != "http://"+siteA+"/p" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
	if food.Sources[0] != food.Source || len(food.Sources) != 1 {
		t.Fatalf("sources: %+v", food.Sources)
	}
}

func toWindows1251(text string) []byte {
	var out []byte
	for _, r := range text {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
		case r >= 0x410 && r <= 0x44F:
			out = append(out, byte(r-0x410+0xC0))
		case r == 0x401:
			out = append(out, 0xA8)
		case r == 0x451:
			out = append(out, 0xB8)
		default:
			out = append(out, ' ')
		}
	}
	return out
}

func TestPageBodyIsReadOnlyUpToTwoMegabytes(t *testing.T) {
	padding := make([]byte, 2<<20+1000)
	for i := range padding {
		padding[i] = ' '
	}
	body := "<html><body><h1>Zorvex</h1>" + string(padding) + "<p>На 100 г: белки 12,5 жиры 20 углеводы 55 ккал 452</p></body></html>"
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveHTML(siteA+"/p", body)
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestNonTextPageIsNotConfirmed(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/p")})))
	w.site.serveRaw(siteA+"/p", sitePage{body: zorvexPage(), contentType: "application/pdf"})
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestRedirectIsFollowedToAnotherPublicHost(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/old")})))
	w.site.serveRaw(siteA+"/old", sitePage{status: 301, location: "http://" + siteB + "/new"})
	w.site.serveHTML(siteB+"/new", zorvexPage())
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || food.Source != "http://"+siteA+"/old" {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestRedirectLoopIsStopped(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/loop")})))
	w.site.serveRaw(siteA+"/loop", sitePage{status: 302, location: "http://" + siteA + "/loop"})
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if hits := w.site.hitsOn(siteA + "/loop"); hits != redirectsAtMost+1 {
		t.Fatalf("hits %d, want %d", hits, redirectsAtMost+1)
	}
}

func TestWeightsAreKeptOnlyWhenThePagePrintsThem(t *testing.T) {
	claim := goodClaim("http://"+siteA+"/p").with("pack_g", 40).with("piece_g", 99).with("pieces", 4)
	body := "<html><body><h1>Zorvex</h1><p>Масса нетто 40 г, в упаковке 4 шт.</p><p>Пищевая ценность на 100 г: белки 12,5 жиры 20 углеводы 55 ккал 452</p></body></html>"
	w := newWorld(t, answering(replyWith([]pageClaim{claim})))
	w.site.serveHTML(siteA+"/p", body)
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.PackGrams != 40 || food.Pieces != 4 || food.PieceGrams != 10 {
		t.Fatalf("pack=%v piece=%v pieces=%d", food.PackGrams, food.PieceGrams, food.Pieces)
	}
}

func TestABoxAndItsPiecesComeFromOnePage(t *testing.T) {
	weighed := func(site string, pack float64, pieces int, quote string) pageClaim {
		c := goodClaim("http://"+site+"/p").with("pack_g", pack).with("quote", "На 100 г: белки 12,5 г, жиры 20 г, углеводы 55 г, 452 ккал. "+quote)
		if pieces > 0 {
			c = c.with("pieces", pieces)
		}
		return c
	}
	w := newWorld(t, answering(replyWith([]pageClaim{weighed(siteA, 125, 0, "Коробка 125 г"), weighed(siteB, 200, 16, "Коробка 200 г, 16 шт")})))
	for _, site := range []string{siteA, siteB} {
		w.site.serveHTML(site+"/p", pageWithoutNumbers)
	}
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.PackGrams != 125 || food.Pieces != 0 || food.PieceGrams != 12.5 {
		t.Fatalf("pack=%v piece=%v pieces=%d", food.PackGrams, food.PieceGrams, food.Pieces)
	}
}

func TestTheWeightOfAPieceIsTheMiddleOfThePages(t *testing.T) {
	weighed := func(site string, pack, piece float64, pieces int) pageClaim {
		return goodClaim("http://"+site+"/p").with("pack_g", pack).with("piece_g", piece).with("pieces", pieces).
			with("quote", "На 100 г: белки 12,5 г, жиры 20 г, углеводы 55 г, 452 ккал. Упаковка "+trimFloat(pack)+" г, "+trimFloat(piece)+" г, "+trimFloat(float64(pieces))+" шт")
	}
	w := newWorld(t, answering(replyWith([]pageClaim{weighed(siteA, 40, 10, 4), weighed(siteB, 50, 12.5, 4), weighed(siteC, 45, 11, 4)})))
	for _, site := range []string{siteA, siteB, siteC} {
		w.site.serveHTML(site+"/p", pageWithoutNumbers)
	}
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if food.PackGrams != 40 || food.PieceGrams != 11 || food.Pieces != 4 {
		t.Fatalf("pack=%v piece=%v pieces=%d", food.PackGrams, food.PieceGrams, food.Pieces)
	}
}

func trimFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func TestModelFailureIsAnErrorAndIsNotRememberedAsMissing(t *testing.T) {
	llm := failing(errGatewayDown)
	w := newWorld(t, llm)
	q := zorvexQuery()
	if _, ok, err := w.finder.Find(context.Background(), q); ok || !errors.Is(err, errGatewayDown) {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if _, saved := w.store.row(q.Key()); saved {
		t.Fatal("a failure was remembered")
	}
	llm.answer = func(openrouter.ChatRequest, int) (string, error) {
		return replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), nil
	}
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	if _, ok, err := w.finder.Find(context.Background(), q); err != nil || !ok {
		t.Fatalf("the retry: ok=%v err=%v", ok, err)
	}
}

func TestUnreadableAnswerIsAnErrorAndIsNotRemembered(t *testing.T) {
	for _, text := range []string{"", "не нашёл ничего", `{"oops":true}`, `{"products":[{"n":1}]}`} {
		w := newWorld(t, answering(text))
		_, ok, err := w.finder.Find(context.Background(), zorvexQuery())
		if ok || err == nil {
			t.Errorf("%q: ok=%v err=%v", text, ok, err)
		}
		if _, saved := w.store.row(zorvexQuery().Key()); saved {
			t.Errorf("%q: remembered", text)
		}
	}
}

func TestCoreFailureOnLookupStopsBeforeTheSearch(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	w.store.readErr = errors.New("core is down")
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || err == nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if w.llm.calls() != 0 {
		t.Fatal("searched with no way to remember the answer")
	}
}

func TestFailureToSaveStillReturnsTheFinding(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	w.store.saveErr = errors.New("core is down")
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok || !near(food.Kcal, 452) {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestConcurrentCallsForOneProductShareOneSearch(t *testing.T) {
	llm := answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}))
	llm.delay = 150 * time.Millisecond
	w := newWorld(t, llm)
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())

	var wg sync.WaitGroup
	results := make([]Found, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
			results[i] = Found{Food: food, OK: ok, Err: err}
		}()
	}
	wg.Wait()
	for i, r := range results {
		if r.Err != nil || !r.OK || !near(r.Food.Kcal, 452) {
			t.Fatalf("call %d: %+v", i, r)
		}
	}
	if w.llm.calls() != 1 || w.site.hitsOn(siteA+"/zorvex") != 1 {
		t.Fatalf("llm=%d page=%d", w.llm.calls(), w.site.hitsOn(siteA+"/zorvex"))
	}
}

func TestCancelledCallerDoesNotSpoilTheSharedSearch(t *testing.T) {
	llm := answering(replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}))
	llm.delay = 150 * time.Millisecond
	w := newWorld(t, llm)
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())

	cancelled, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var first, second Found
	wg.Add(2)
	go func() {
		defer wg.Done()
		food, ok, err := w.finder.Find(cancelled, zorvexQuery())
		first = Found{Food: food, OK: ok, Err: err}
	}()
	go func() {
		defer wg.Done()
		time.Sleep(40 * time.Millisecond)
		food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
		second = Found{Food: food, OK: ok, Err: err}
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	wg.Wait()
	if !errors.Is(first.Err, context.Canceled) {
		t.Errorf("the cancelled caller: %+v", first)
	}
	if second.Err != nil || !second.OK || w.llm.calls() != 1 {
		t.Errorf("the second caller: %+v calls=%d", second, w.llm.calls())
	}
}

func TestAProductMissedAtFirstIsFoundByTheSecondSearch(t *testing.T) {
	w := newWorld(t, &fakeLLM{answer: func(_ openrouter.ChatRequest, call int) (string, error) {
		if call == 1 {
			return replyWith(nil), nil
		}
		return replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), nil
	}})
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok || !near(food.Kcal, 452) || w.llm.calls() != 2 {
		t.Errorf("food=%+v ok=%v err=%v calls=%d", food, ok, err, w.llm.calls())
	}
}

func TestASecondSearchTurnedAwayIsNotRememberedAsMissing(t *testing.T) {
	unpaid := &openrouter.HTTPError{Status: http.StatusPaymentRequired}
	llm := &fakeLLM{answer: func(_ openrouter.ChatRequest, call int) (string, error) {
		if call == 1 {
			return replyWith(nil), nil
		}
		return "", unpaid
	}}
	w := newWorld(t, llm)
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || !errors.Is(err, unpaid) {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if _, saved := w.store.row(zorvexQuery().Key()); saved {
		t.Fatal("a half of a search was remembered as «no such product»")
	}
}
