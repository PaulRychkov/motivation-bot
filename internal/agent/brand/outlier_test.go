package brand

import (
	"context"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

func thin(address string) pageClaim {
	return goodClaim(address).with("kcal", 170).with("protein", 6).with("fat", 6).with("carbs", 23).
		with("quote", "На 100 г: белки 6 г, жиры 6 г, углеводы 23 г, 170 ккал")
}

func thinPage() string { return nutritionHTML("100", "170", "6", "6", "23") }

func TestALonePageFarFromTwoOtherSitesLoses(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{
		thin("http://" + siteA + "/zorvex"), goodClaim("http://" + siteB + "/zorvex"), goodClaim("http://" + siteC + "/zorvex"),
	})))
	w.site.serveHTML(siteA+"/zorvex", thinPage())
	w.site.serveHTML(siteB+"/zorvex", pageWithoutNumbers)
	w.site.serveStatus(siteC+"/zorvex", 403, "")
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || !near(food.Kcal, 452) {
		t.Fatalf("one odd page won over two sites: food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestALonePageContradictedOnceIsSearchedAgain(t *testing.T) {
	llm := &fakeLLM{answer: func(_ openrouter.ChatRequest, call int) (string, error) {
		if call == 1 {
			return replyWith([]pageClaim{thin("http://" + siteA + "/zorvex"), goodClaim("http://" + siteB + "/zorvex")}), nil
		}
		return replyWith([]pageClaim{goodClaim("http://" + siteC + "/zorvex")}), nil
	}}
	w := newWorld(t, llm)
	w.site.serveHTML(siteA+"/zorvex", thinPage())
	w.site.serveStatus(siteB+"/zorvex", 403, "")
	w.site.serveHTML(siteC+"/zorvex", zorvexPage())
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || !near(food.Kcal, 452) || llm.calls() != 2 {
		t.Fatalf("food=%+v ok=%v err=%v calls=%d", food, ok, err, llm.calls())
	}
	if w.site.hitsOn(siteA+"/zorvex") != 1 {
		t.Errorf("a page already read was read again: %d", w.site.hitsOn(siteA+"/zorvex"))
	}
}

func TestAnUnresolvedContradictionIsNotAnswered(t *testing.T) {
	w := newWorld(t, answering(replyWith([]pageClaim{thin("http://" + siteA + "/zorvex"), goodClaim("http://" + siteB + "/zorvex")})))
	w.site.serveHTML(siteA+"/zorvex", thinPage())
	w.site.serveStatus(siteB+"/zorvex", 403, "")
	food, ok, _ := w.finder.Find(context.Background(), zorvexQuery())
	if ok || w.llm.calls() != 2 {
		t.Fatalf("an unsupported page was taken: food=%+v ok=%v calls=%d", food, ok, w.llm.calls())
	}
}

func TestALonePageSupportedByAnotherSiteStands(t *testing.T) {
	supporting := thin("http://"+siteB+"/zorvex").with("kcal", 172)
	w := newWorld(t, answering(replyWith([]pageClaim{
		thin("http://" + siteA + "/zorvex"), supporting.with("quote", "На 100 г: белки 6 г, жиры 6 г, углеводы 23 г, 172 ккал"), goodClaim("http://" + siteC + "/zorvex"),
	})))
	w.site.serveHTML(siteA+"/zorvex", thinPage())
	w.site.serveStatus(siteB+"/zorvex", 403, "")
	w.site.serveStatus(siteC+"/zorvex", 403, "")
	food, ok, err := w.finder.Find(context.Background(), zorvexQuery())
	if err != nil || !ok || !near(food.Kcal, 170) || w.llm.calls() != 1 {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}
