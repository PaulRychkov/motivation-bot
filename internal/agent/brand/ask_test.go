package brand

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

func TestSearchRequestUsesTheGatewaySearchTool(t *testing.T) {
	w := newWorld(t, answering(replyWith(nil)))
	if _, _, err := w.finder.Find(context.Background(), zorvexQuery()); err != nil {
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
	for _, want := range []string{"1. как написал пользователь: зорвекс; продукт: сухарики лосось сыр; бренд (догадка бота): Zorvex", `{"products":[{"n":1,"pages":`, "per_g", "quote", "variant"} {
		if !strings.Contains(user, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, user)
		}
	}
	if strings.Contains(user, zorvexQuery().Message) {
		t.Error("the user's whole message went to the gateway")
	}
	system := sent.Messages[0].Content
	for _, want := range []string{"никогда не считай", "пустой список", "каждому продукту ищи отдельно"} {
		if !strings.Contains(strings.ToLower(system), strings.ToLower(want)) {
			t.Errorf("the system prompt lacks %q", want)
		}
	}
}

func TestParseAnswerIsTolerant(t *testing.T) {
	for name, tc := range map[string]struct {
		content  string
		count    int
		answered []bool
		claims   []int
	}{
		"text around the json":                      {"Вот результат:\n```json\n{\"products\":[{\"n\":1,\"pages\":[{\"url\":\"http://a.test/x\"}]}]}\n```\nГотово.", 1, []bool{true}, []int{1}},
		"numbers as strings with a comma and nulls": {`{"products":[{"n":"1","pages":[{"url":"http://a.test/x","kcal":"452,5 ккал","protein":null,"fat":"","carbs":"55","per_g":" 100 г","same_product":"да"}]}]}`, 1, []bool{true}, []int{1}},
		"explicit empty list":                       {`{"products":[{"n":1,"pages":[]}]}`, 1, []bool{true}, []int{0}},
		"null pages":                                {`{"products":[{"n":1,"pages":null}]}`, 1, []bool{true}, []int{0}},
		"pages key absent":                          {`{"products":[{"n":1}]}`, 1, []bool{false}, []int{0}},
		"product absent from the answer":            {`{"products":[{"n":2,"pages":[]}]}`, 2, []bool{false, true}, []int{0, 0}},
		"products out of order":                     {`{"products":[{"n":2,"pages":[{"url":"http://b.test"}]},{"n":1,"pages":[]}]}`, 2, []bool{true, true}, []int{0, 1}},
		"no numbers, by position":                   {`{"products":[{"pages":[{"url":"http://a.test"}]},{"pages":[]}]}`, 2, []bool{true, true}, []int{1, 0}},
		"unknown number is ignored":                 {`{"products":[{"n":9,"pages":[]},{"n":1,"pages":[]}]}`, 1, []bool{true}, []int{0}},
		"first answer of a number wins":             {`{"products":[{"n":1,"pages":[]},{"n":1,"pages":[{"url":"http://a.test"}]}]}`, 1, []bool{true}, []int{0}},
		"a single product answered with pages":      {`{"pages":[{"url":"http://a.test"}]}`, 1, []bool{true}, []int{1}},
		"a bare list for a single product":          {`[{"url":"http://a.test"},{"url":"http://b.test"}]`, 1, []bool{true}, []int{2}},
		"quote as a list":                           {`{"products":[{"n":1,"pages":[{"url":"http://a.test","quote":["раз 1","два 2"]}]}]}`, 1, []bool{true}, []int{1}},
	} {
		got, err := parseAnswer(tc.content, tc.count)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		answered, claims := make([]bool, len(got)), make([]int, len(got))
		for i, p := range got {
			answered[i], claims[i] = p.Answered, len(p.Claims)
		}
		if !slices.Equal(answered, tc.answered) || !slices.Equal(claims, tc.claims) {
			t.Errorf("%s: answered=%v claims=%v, want %v %v", name, answered, claims, tc.answered, tc.claims)
		}
	}
}

func TestParseAnswerReadsLooseValues(t *testing.T) {
	got, err := parseAnswer(`{"products":[{"n":1,"pages":[{"url":"http://a.test/x","kcal":"452,5 ккал","protein":null,"fat":"","carbs":"55","per_g":" 100 г","same_product":"да","variant":1,"quote":["a","b"]}]}]}`, 1)
	if err != nil {
		t.Fatal(err)
	}
	c := got[0].Claims[0]
	if !c.Kcal.Set || c.Kcal.Value != 452.5 || c.Protein.Set || c.Fat.Set || !c.Carbs.Set || c.PerGrams.Value != 100 {
		t.Errorf("numbers: %+v", c)
	}
	if !bool(c.SameProduct) || !bool(c.Variant) || string(c.Quote) != "a … b" {
		t.Errorf("flags and text: %+v", c)
	}
}

func TestParseAnswerRefusesWhatItCannotRead(t *testing.T) {
	for _, content := range []string{"нет данных", `{"answer":"нет"}`, `{"products":`, ""} {
		if _, err := parseAnswer(content, 1); !errors.Is(err, errUnreadable) {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestSeveralProductsGoIntoOneRequestInTheOrderOfTheQueries(t *testing.T) {
	w := newWorld(t, answering(replyWith(
		[]pageClaim{goodClaim("http://" + siteA + "/zorvex")},
		nil,
	)))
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

	if w.llm.calls() != 2 {
		t.Fatalf("%d requests for one message, want one for all and one more for what was not found", w.llm.calls())
	}
	if again := w.llm.request(1); productCount(again) != 1 || !strings.Contains(again.Messages[1].Content, "1. как написал пользователь: лумино") {
		t.Errorf("the second request is not about the missed product alone: %s", again.Messages[1].Content)
	}
	request := w.llm.request(0)
	user := request.Messages[1].Content
	if productCount(request) != 2 || !strings.Contains(user, "1. как написал пользователь: зорвекс") || !strings.Contains(user, "2. как написал пользователь: лумино") || strings.Contains(user, "Mellowa") {
		t.Errorf("the prompt does not list exactly the products left:\n%s", user)
	}
	if request.MaxTokens != 2000+1500*2 {
		t.Errorf("max_tokens %d", request.MaxTokens)
	}
	if row, kept := w.store.row(second.Key()); !kept || !row.Missing {
		t.Errorf("an explicitly empty list must be remembered as missing: %+v", row)
	}
}

func TestProductMissingFromTheAnswerIsAnErrorAndIsNotRemembered(t *testing.T) {
	w := newWorld(t, answering(`{"products":[{"n":1,"pages":[]}]}`))
	other := Query{Brand: "Lumino", Said: "лумино", Product: "чипсы", Message: "лумино"}
	got := w.finder.FindAll(context.Background(), []Query{zorvexQuery(), other})
	if got[0].Err != nil || got[0].OK || !got[0].Food.Missing {
		t.Errorf("[0]: %+v", got[0])
	}
	if !errors.Is(got[1].Err, ErrNoAnswer) || got[1].OK {
		t.Errorf("[1]: %+v", got[1])
	}
	if _, saved := w.store.row(other.Key()); saved {
		t.Error("a product the model skipped was remembered")
	}
	if _, saved := w.store.row(zorvexQuery().Key()); !saved {
		t.Error("the answered product was not remembered")
	}
}

func TestModelFailureFailsEveryProductOfTheRequest(t *testing.T) {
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

func TestManyProductsAreSplitIntoRequests(t *testing.T) {
	llm := &fakeLLM{answer: emptyForEveryProduct}
	w := newWorld(t, llm)
	var queries []Query
	var spoken []string
	for _, name := range []string{"aldor", "belmo", "corvi", "dunex", "elvio", "farox", "gelto", "hovix"} {
		spoken = append(spoken, name)
		queries = append(queries, Query{Brand: strings.ToUpper(name), Said: name, Product: "батончик", Message: ""})
	}
	for i := range queries {
		queries[i].Message = strings.Join(spoken, " ")
	}
	got := w.finder.FindAll(context.Background(), queries)
	for i, f := range got {
		if f.Err != nil || f.OK || !f.Food.Missing || !strings.EqualFold(f.Food.Brand, spoken[i]) {
			t.Errorf("[%d]: %+v", i, f)
		}
	}
	if llm.calls() != 6 {
		t.Fatalf("%d requests, want three and a second try of each", llm.calls())
	}
	var sizes []int
	for i := range llm.calls() {
		sizes = append(sizes, productCount(llm.request(i)))
	}
	slices.Sort(sizes)
	if !slices.Equal(sizes, []int{2, 2, 3, 3, 3, 3}) {
		t.Fatalf("request sizes %v", sizes)
	}
}

func TestTheSameProductTwiceInOneMessageIsSearchedOnce(t *testing.T) {
	llm := &fakeLLM{answer: emptyForEveryProduct}
	w := newWorld(t, llm)
	got := w.finder.FindAll(context.Background(), []Query{zorvexQuery(), zorvexQuery()})
	if llm.calls() != 1 || productCount(llm.request(0)) != 1 {
		t.Fatalf("requests=%d products=%d", llm.calls(), productCount(llm.request(0)))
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
