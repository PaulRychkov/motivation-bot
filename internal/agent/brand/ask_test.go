package brand

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

func TestSearchRequestUsesTheGatewaySearchTool(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	q := zorvexQuery()
	q.Message = "утром каша, " + q.Message
	if _, _, err := w.finder.Find(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(w.llm.request(0))
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Model     string            `json:"model"`
		MaxTokens int               `json:"max_tokens"`
		Tools     []json.RawMessage `json:"tools"`
		Messages  []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Model != "test/search-model" || len(sent.Tools) != 1 || sent.MaxTokens != 3500 {
		t.Fatalf("model=%q tools=%d max_tokens=%d", sent.Model, len(sent.Tools), sent.MaxTokens)
	}
	if got := string(sent.Tools[0]); got != `{"type":"vercel:parallel_search","config":{"mode":"fast"}}` {
		t.Fatalf("tool entry: %s", got)
	}
	if len(sent.Messages) != 2 || sent.Messages[0].Role != "system" || sent.Messages[1].Role != "user" {
		t.Fatalf("messages: %+v", sent.Messages)
	}
	user := sent.Messages[1].Content
	for _, want := range []string{"Как написал пользователь: зорвекс; продукт: сухарики лосось сыр; бренд (догадка бота): Zorvex", `{"pages":[{"url":`, "per_g", "quote", "variant"} {
		if !strings.Contains(user, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, user)
		}
	}
	if strings.Contains(user, "каша") {
		t.Error("the user's whole message went to the gateway")
	}
	system := sent.Messages[0].Content
	for _, want := range []string{"никогда не считай", "пустой список", "другими словами"} {
		if !strings.Contains(strings.ToLower(system), strings.ToLower(want)) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
}

func TestParseAnswerIsTolerant(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		claims  int
	}{
		"plain":                       {`{"pages":[{"url":"http://a.test"}]}`, 1},
		"text around the json":        {"Вот результат:\n```json\n{\"pages\":[{\"url\":\"http://a.test/x\"}]}\n```\nГотово.", 1},
		"numbers as strings":          {`{"pages":[{"url":"http://a.test/x","kcal":"452,5 ккал","protein":null,"fat":"","carbs":"55","per_g":" 100 г","same_product":"да"}]}`, 1},
		"explicit empty list":         {`{"pages":[]}`, 0},
		"null pages":                  {`{"pages":null}`, 0},
		"wrapped into products":       {`{"products":[{"n":1,"pages":[{"url":"http://a.test"}]}]}`, 1},
		"wrapped and empty":           {`{"products":[{"n":1,"pages":[]}]}`, 0},
		"a bare list":                 {`[{"url":"http://a.test"},{"url":"http://b.test"}]`, 2},
		"quote as a list":             {`{"pages":[{"url":"http://a.test","quote":["раз 1","два 2"]}]}`, 1},
		"cut in the middle of a page": {`{"pages":[{"url":"http://a.test"},{"url":"http://b.test"},{"url":"http://c.te`, 2},
		"cut inside of a wrapper":     {`{"products":[{"n":1,"pages":[{"url":"http://a.test","kcal":452},{"url":"http://b.test","kc`, 1},
	} {
		if got, err := parseAnswer(tc.content); err != nil || len(got) != tc.claims {
			t.Errorf("%s: %d pages, %v, want %d", name, len(got), err, tc.claims)
		}
	}
}

func TestParseAnswerReadsLooseValues(t *testing.T) {
	got, err := parseAnswer(`{"pages":[{"url":"http://a.test/x","kcal":"452,5 ккал","protein":null,"fat":"","carbs":"55","per_g":" 100 г","same_product":"да","variant":1,"quote":["a","b"]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	c := got[0]
	if !c.Kcal.Set || c.Kcal.Value != 452.5 || c.Protein.Set || c.Fat.Set || !c.Carbs.Set || c.PerGrams.Value != 100 {
		t.Errorf("numbers: %+v", c)
	}
	if !bool(c.SameProduct) || !bool(c.Variant) || string(c.Quote) != "a … b" {
		t.Errorf("flags and text: %+v", c)
	}
}

func TestParseAnswerRefusesWhatItCannotRead(t *testing.T) {
	for _, content := range []string{"нет данных", `{"answer":"нет"}`, `{"products":`, `{"products":[{"n":1}]}`, `{"pages":[{"url":"http://a.te`, ""} {
		if _, err := parseAnswer(content); !errors.Is(err, errUnreadable) {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestEveryProductIsSearchedByItsOwnRequest(t *testing.T) {
	w := newWorld(t, &fakeLLM{answer: func(req openrouter.ChatRequest, _ int) (string, error) {
		if asksAbout(req, "зорвекс") {
			return replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), nil
		}
		return replyWith(nil), nil
	}})
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	cachedQuery := Query{Brand: "Mellowa", Said: "меллова", Product: "батончик", Message: "батончик меллова"}
	w.store.rows[cachedQuery.Key()] = modelsBrandFound(cachedQuery.Key(), 390, w.clock)
	second := Query{Brand: "Lumino", Said: "лумино", Product: "чипсы", Message: "чипсы лумино"}
	queries := []Query{
		zorvexQuery(),
		{Brand: "Курица", Said: "куриная ножка", Product: "ножка", Message: "куриная ножка"},
		cachedQuery,
		second,
	}

	got := w.finder.FindAll(context.Background(), queries)
	if len(got) != 4 {
		t.Fatalf("results: %d", len(got))
	}
	if !got[0].OK || got[0].Err != nil || !near(got[0].Food.Kcal, 452) || got[0].Food.Brand != "Zorvex" {
		t.Errorf("[0]: %+v", got[0])
	}
	if got[1].OK || !errors.Is(got[1].Err, ErrNotBrand) {
		t.Errorf("[1]: %+v", got[1])
	}
	if !got[2].OK || got[2].Err != nil || got[2].Food.Kcal != 390 {
		t.Errorf("[2]: %+v", got[2])
	}
	if got[3].OK || got[3].Err != nil || !got[3].Food.Missing || got[3].Food.Brand != "Lumino" {
		t.Errorf("[3]: %+v", got[3])
	}

	asked := map[string]int{}
	for i := range w.llm.calls() {
		for _, said := range []string{"зорвекс", "лумино", "меллова"} {
			if asksAbout(w.llm.request(i), said) {
				asked[said]++
			}
		}
	}
	if w.llm.calls() != 3 || asked["зорвекс"] != 1 || asked["лумино"] != 2 {
		t.Errorf("%d requests %v, want one for the found product and two for the missed one", w.llm.calls(), asked)
	}
	if row, kept := w.store.row(second.Key()); !kept || !row.Missing {
		t.Errorf("a product searched twice in vain must be remembered as missing: %+v", row)
	}
}

func TestAnUnreadableAnswerIsAskedAgain(t *testing.T) {
	w := newWorld(t, &fakeLLM{answer: func(_ openrouter.ChatRequest, call int) (string, error) {
		if call == 1 {
			return "Не получилось оформить ответ", nil
		}
		return replyWith([]pageClaim{goodClaim("http://" + siteA + "/zorvex")}), nil
	}})
	w.site.serveHTML(siteA+"/zorvex", zorvexPage())
	if food, ok, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil || !ok || w.llm.calls() != 2 {
		t.Fatalf("food=%+v ok=%v err=%v calls=%d", food, ok, err, w.llm.calls())
	}
}

func TestAnUnreadableAnswerIsNotRememberedAsMissing(t *testing.T) {
	w := newWorld(t, answering("Не получилось оформить ответ"))
	if _, ok, err := w.finder.Find(context.Background(), zorvexQuery()); ok || !errors.Is(err, errUnreadable) || w.llm.calls() != 2 {
		t.Fatalf("ok=%v err=%v calls=%d", ok, err, w.llm.calls())
	}
	if _, saved := w.store.row(zorvexQuery().Key()); saved {
		t.Error("a product without an answer was remembered")
	}
}

func TestModelFailureFailsEveryProduct(t *testing.T) {
	w := newWorld(t, failing(errGatewayDown))
	other := Query{Brand: "Lumino", Said: "лумино", Product: "чипсы", Message: "лумино"}
	for i, f := range w.finder.FindAll(context.Background(), []Query{zorvexQuery(), other}) {
		if !errors.Is(f.Err, errGatewayDown) || f.OK {
			t.Errorf("[%d]: %+v", i, f)
		}
	}
	if _, saves := w.store.touched(); saves != 0 {
		t.Fatal("a failure was remembered")
	}
}

func TestManyProductsAreSearchedSideBySideWithinTheLimit(t *testing.T) {
	var mu sync.Mutex
	running, most := 0, 0
	llm := &fakeLLM{answer: func(openrouter.ChatRequest, int) (string, error) {
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		return replyWith(nil), nil
	}}
	w := newWorld(t, llm)
	var queries []Query
	spoken := []string{"aldor", "belmo", "corvi", "dunex", "elvio", "farox", "gelto", "hovix"}
	for _, name := range spoken {
		queries = append(queries, Query{Brand: strings.ToUpper(name), Said: name, Product: "батончик", Message: strings.Join(spoken, " ")})
	}
	for i, f := range w.finder.FindAll(context.Background(), queries) {
		if f.Err != nil || f.OK || !f.Food.Missing || !strings.EqualFold(f.Food.Brand, spoken[i]) {
			t.Errorf("[%d]: %+v", i, f)
		}
	}
	if llm.calls() != len(spoken)*searchAttempts || most < 2 || most > searchesInParallel {
		t.Fatalf("%d requests, %d at once", llm.calls(), most)
	}
}

func TestTheSameProductTwiceInOneMessageIsSearchedOnce(t *testing.T) {
	llm := &fakeLLM{answer: nothingFound}
	w := newWorld(t, llm)
	got := w.finder.FindAll(context.Background(), []Query{zorvexQuery(), zorvexQuery()})
	if llm.calls() != searchAttempts {
		t.Fatalf("requests=%d", llm.calls())
	}
	if got[0].Err != nil || got[1].Err != nil || !got[0].Food.Missing || !got[1].Food.Missing {
		t.Fatalf("%+v", got)
	}
}

func TestFindAllOfNothingMakesNoCalls(t *testing.T) {
	w := newWorld(t, failing(errGatewayDown))
	if got := w.finder.FindAll(context.Background(), nil); len(got) != 0 || w.llm.calls() != 0 {
		t.Fatalf("%v %d", got, w.llm.calls())
	}
}

func TestPlainFunctionToolsAreNotTouchedByTheSearchEntry(t *testing.T) {
	raw, err := json.Marshal(openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{Name: "x"}})
	if err != nil || string(raw) != `{"type":"function","function":{"name":"x"}}` {
		t.Fatalf("%s %v", raw, err)
	}
}

func TestTheSearchSeesHowMuchHeHad(t *testing.T) {
	q := Query{Brand: "Zorvex", Said: "зорвекс", Product: "зорвекс шоколадный", Message: "Еда сегодня\n\nхлеб 30г\nмасло, Зорвекс шоколадный 200мл, сыр 20г"}
	prompt := searchPrompt(q)
	if !strings.Contains(prompt, "Его слова об этой еде: Зорвекс шоколадный 200мл\n") {
		t.Fatalf("the search does not see the line with the amount:\n%s", prompt)
	}
	if strings.Contains(prompt, "хлеб") || strings.Contains(prompt, "сыр 20г") || strings.Contains(prompt, "масло") {
		t.Fatalf("the search sees the other foods:\n%s", prompt)
	}
	q.Message = "что-то другое"
	if strings.Contains(searchPrompt(q), "Его слова") {
		t.Fatal("a line was made up")
	}
}
