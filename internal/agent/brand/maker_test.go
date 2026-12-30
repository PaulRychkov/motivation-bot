package brand

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

const (
	chainMenu   = "http://www.zorvex.test/menu.pdf"
	foreignShop = "http://" + siteA + "/p"
)

func menuPage() string {
	return `<html><head><title>Zorvex</title></head><body><table><tr><td>Продукт</td><td>Вес, г</td><td>Белки</td><td>Жиры</td><td>Углеводы</td><td>Ккал</td></tr>` +
		`<tr><td>Стрипсы (2)</td><td>72</td><td>12,0</td><td>7,2</td><td>13,0</td><td>165</td></tr></table></body></html>`
}

func menuClaim() pageClaim {
	return pageClaim{
		"url": "", "title": "Стрипсы (2)", "same_product": true, "kcal": 165, "protein": 12, "fat": 7.2, "carbs": 13,
		"per_g": 72, "pack_g": 72, "pieces": 2, "quote": "Стрипсы (2) 72 12,0 7,2 13,0 165",
	}
}

func stageOf(req openrouter.ChatRequest) string { return req.Messages[0].Content }

func chainWorld(t *testing.T, addresses []string, read []pageClaim) *world {
	t.Helper()
	abroad := goodClaim(foreignShop)
	w := newWorld(t, &fakeLLM{answer: func(req openrouter.ChatRequest, _ int) (string, error) {
		switch stageOf(req) {
		case systemPromptForMaker:
			pages := []map[string]string{}
			for _, address := range addresses {
				pages = append(pages, map[string]string{"url": address})
			}
			raw, err := json.Marshal(map[string]any{"pages": pages})
			return string(raw), err
		case systemPromptForExcerpt:
			return replyWith(read), nil
		}
		return replyWith([]pageClaim{abroad}), nil
	}})
	w.site.serveHTML(siteA+"/p", zorvexPage())
	w.site.serveHTML("www.zorvex.test/menu.pdf", menuPage())
	return w
}

func atHome(product string) Query {
	return Query{Brand: "Zorvex", Said: "зорвекс", Product: product, Message: "зорвекс " + product, Place: "Europe/Paris"}
}

func TestTheMenuOfTheChainDecidesOverAForeignPage(t *testing.T) {
	w := chainWorld(t, []string{chainMenu}, []pageClaim{menuClaim()})
	food, ok, err := w.finder.Find(context.Background(), atHome("стрипсы"))
	if err != nil || !ok || food.Kcal != 229.2 || food.PackGrams != 72 || food.Pieces != 2 {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestTheSiteOfOneMakerIsSearchedOnceForAllItsProducts(t *testing.T) {
	w := chainWorld(t, []string{chainMenu}, []pageClaim{menuClaim()})
	w.finder.FindAll(context.Background(), []Query{atHome("стрипсы"), atHome("картошка фри"), atHome("бургер")})
	searches := 0
	for i := range w.llm.calls() {
		if stageOf(w.llm.request(i)) == systemPromptForMaker {
			searches++
		}
	}
	if searches != 1 || w.site.hitsOn("www.zorvex.test/menu.pdf") < 1 {
		t.Fatalf("searches=%d hits=%d", searches, w.site.hitsOn("www.zorvex.test/menu.pdf"))
	}
}

func TestWithoutAPageOfTheMakerTheOthersDecide(t *testing.T) {
	w := chainWorld(t, nil, nil)
	if food, ok, err := w.finder.Find(context.Background(), atHome("сухарики лосось сыр")); err != nil || !ok || food.Kcal != 452 {
		t.Fatalf("food=%+v ok=%v err=%v", food, ok, err)
	}
}

func TestALongPageIsCutToItsHeadAndTheRowsAboutTheProduct(t *testing.T) {
	filler := strings.Repeat("кофе чёрный 200 0,1 0,0 0,4 2 ", 3000)
	text := "Продукт Вес Белки Жиры Углеводы Ккал " + filler + "Стрипсы (2) 72 12,0 7,2 13,0 165 " + filler
	got := excerpt(text, atHome("стрипсы"))
	if !strings.HasPrefix(got, "Продукт Вес Белки") || !strings.Contains(got, "Стрипсы (2) 72 12,0 7,2 13,0 165") || len([]rune(got)) > excerptRunes+100 {
		t.Fatalf("runes=%d", len([]rune(got)))
	}
}

func TestALongMenuKeepsEveryRowWithFiguresEvenUnderAnotherName(t *testing.T) {
	var menu strings.Builder
	menu.WriteString("Продукт Вес Белки Жиры Углеводы Ккал\n")
	for i := range 18 {
		menu.WriteString("Состав и условия хранения\n" + strings.Repeat("описание блюда без единой цифры ", 100) + string(rune('а'+i)) + "\n")
	}
	menu.WriteString("Куриные пальчики (2)\n72 12,0 7,2 13,0 165\n")
	got := excerpt(menu.String(), atHome("стрипсы"))
	if !strings.Contains(got, "Куриные пальчики (2)\n72 12,0 7,2 13,0 165") || strings.Count(got, "Состав и условия хранения") != 1 || len([]rune(got)) > excerptRunes+100 {
		t.Fatalf("runes=%d text=%q", len([]rune(got)), got[max(0, len(got)-300):])
	}
}

func TestTheSameMenuInOtherLanguagesIsNotReadAgain(t *testing.T) {
	const translated = "http://www.zorvex.test/menu_en.pdf"
	w := chainWorld(t, []string{chainMenu, translated}, []pageClaim{menuClaim()})
	w.site.serveHTML("www.zorvex.test/menu_en.pdf", menuPage())
	if _, ok, err := w.finder.Find(context.Background(), atHome("стрипсы")); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	read := 0
	for i := range w.llm.calls() {
		if stageOf(w.llm.request(i)) == systemPromptForExcerpt {
			read++
		}
	}
	if read != 1 {
		t.Fatalf("the menu was read %d times", read)
	}
}
