package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type draftCore struct {
	drafts  int
	opened  int
	refused bool
	beside  []models.DayMeal
}

func (d *draftCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/draft") {
		d.drafts++
		if d.refused {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"invalid","message":"так не бывает: 525 г белка"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(models.MealDraft{Date: "2026-12-14", Lines: []models.MealLine{{Name: "протеин", Grams: 45, Kcal: 170, Protein: 35}}, Beside: d.beside})
		return
	}
	if strings.HasSuffix(r.URL.Path, "/open") {
		open := models.OpenEstimate{Record: "2b3c4d5e-0000-4000-8000-000000000000", Date: "2026-12-14", Lines: []models.MealLine{{Name: "протеин", Grams: 45, Kcal: 170, Protein: 35}}, Beside: d.beside}
		_ = json.NewEncoder(w).Encode(map[string]any{"found": len(d.beside) > 0, "estimate": open})
		return
	}
	d.opened++
	_ = json.NewEncoder(w).Encode(models.FormCard{ID: uuid.New(), Kind: "meal", Text: "card", Answer: "200 ккал"})
}

func checkedTool(t *testing.T, core *draftCore, check func(context.Context, models.MealDraft) (models.MealFaults, error)) *Static {
	t.Helper()
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	const words = "протеин 45 белка"
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, CheckMeal: check}.addMeal(tool)
	return tool
}

const proteinMeal = `{"items":[{"name":"протеин","english":"whey protein powder","amount":"45 белка","group":"other"}]}`

func TestATableThatDisagreesWithHisWordsIsNotRecorded(t *testing.T) {
	core := &draftCore{}
	var saw string
	tool := checkedTool(t, core, func(_ context.Context, draft models.MealDraft) (models.MealFaults, error) {
		saw = draft.Lines[0].Said
		return models.MealFaults{Wrong: []string{"протеин: сказал 45 г белка, в таблице 35"}}, nil
	})
	for range len(mealCheckRounds) {
		if _, err := logMeal(t, tool, proteinMeal); err == nil || !strings.Contains(err.Error(), "45 г белка") || core.opened != 0 {
			t.Fatalf("a wrong table was recorded: %v, opened %d", err, core.opened)
		}
	}
	if !strings.Contains(saw, "45 белка") {
		t.Errorf("the check did not see his words: %q", saw)
	}
	out, err := logMeal(t, tool, proteinMeal)
	if err != nil || core.opened != 1 || !strings.Contains(out, "doubts") {
		t.Errorf("after the retries the doubt must be told: %v, opened %d, %s", err, core.opened, out)
	}
}

func TestAnImpossibleMealStopsBeforeTheRecord(t *testing.T) {
	core := &draftCore{refused: true}
	tool := checkedTool(t, core, func(context.Context, models.MealDraft) (models.MealFaults, error) { return models.MealFaults{}, nil })
	if _, err := logMeal(t, tool, proteinMeal); err == nil || !strings.Contains(err.Error(), "525") || core.opened != 0 {
		t.Errorf("an impossible meal was recorded: %v, opened %d", err, core.opened)
	}
}

func TestRewritingOneLineDoesNotEraseTheRest(t *testing.T) {
	id := uuid.NewString()
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"` + id + `","date":"2026-12-22","data":{"title":"Еда","items":[{"name":"протеин","grams":45,"nutrients":{"kcal":170}},{"name":"лапша со вкусом сыра","grams":200,"nutrients":{"kcal":500}}]}}]`))
	}))
	t.Cleanup(tasks.Close)
	core := &draftCore{}
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(srv.URL), Tasks: tasks.URL, ChatID: 7, Desk: &Desk{}, Now: time.Now}.addMeal(tool)
	_, err := logMeal(t, tool, strings.Replace(proteinMeal, `{"items"`, `{"meal":"`+id[:8]+`","items"`, 1))
	if err == nil || !strings.Contains(err.Error(), "лапша") || core.opened != 0 {
		t.Errorf("the rest of the day was erased: %v, opened %d", err, core.opened)
	}
}

type slowBrands struct{ asked int }

func (b *slowBrands) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	b.asked += len(queries)
	return make([]brand.Found, len(queries))
}

func TestABrandIsSearchedOnceATurn(t *testing.T) {
	brands, desk := &slowBrands{}, &Desk{}
	for _, product := range []string{"бургер с халапеньо маленький", "маленький бургер с халапеньо", "бургер халапеньо маленький"} {
		desk.lookup(context.Background(), brands, []brand.Query{{Brand: "Hardee's", Said: "Хардис", Product: product}})
	}
	desk.lookup(context.Background(), brands, []brand.Query{{Brand: "Hardee's", Said: "Хардис", Product: "картошка фри маленькая"}})
	if brands.asked != 2 {
		t.Errorf("%d searches for a burger and fries", brands.asked)
	}
}

func TestAFigureInTheNameIsTheAmount(t *testing.T) {
	for _, tc := range [][4]string{
		{"капучино 0.3", "", "капучино", "0.3"}, {"доритос 15г", "", "доритос", "15г"}, {"стрипсы 2", "2", "стрипсы", "2"},
		{"батончик 7 days", "", "батончик 7 days", ""}, {"кола", "0.5", "кола", "0.5"},
	} {
		if name, amount := figureOutOfName(tc[0], tc[1], ""); name != tc[2] || amount != tc[3] {
			t.Errorf("%q + %q: %q + %q", tc[0], tc[1], name, amount)
		}
	}
}

func TestAnUnfoundBrandAsksForTheOrdinaryProduct(t *testing.T) {
	core := &draftCore{}
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	const words = "Хардис бургер залапеньо"
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, Brands: &slowBrands{}}.addMeal(tool)
	meal := `{"items":[{"name":"бургер залапеньо","english":"burger","amount":"","brand":"Hardee's","brand_said":"Хардис","group":"ready_dishes"%s}]}`
	if _, err := logMeal(t, tool, strings.Replace(meal, "%s", "", 1)); err == nil || !strings.Contains(err.Error(), "generic") || core.opened != 0 {
		t.Fatalf("an unknown brand without an ordinary product: %v, opened %d", err, core.opened)
	}
	out, err := logMeal(t, tool, strings.Replace(meal, "%s", `,"generic":"бургер с говядиной"`, 1))
	if err != nil || core.opened != 1 || !strings.Contains(out, "brands_not_found") {
		t.Errorf("with an ordinary product: %v, opened %d, %s", err, core.opened, out)
	}
}

type lateBrands struct{ asked int }

func (b *lateBrands) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	b.asked++
	out := make([]brand.Found, len(queries))
	for i := range out {
		if b.asked == 1 {
			out[i].Err = context.DeadlineExceeded
			continue
		}
		out[i] = brand.Found{OK: true, Food: models.BrandFood{Kcal: 43}}
	}
	return out
}

func TestABrandFoundLateIsStillUsed(t *testing.T) {
	brands, desk := &lateBrands{}, &Desk{}
	ask := func(product string) brand.Found {
		return desk.lookup(context.Background(), brands, []brand.Query{{Brand: "Dr Pepper", Said: "др пеппер", Product: product}})[0]
	}
	if first := ask("др пеппер"); first.OK {
		t.Fatalf("found at once: %+v", first)
	}
	for range 2 {
		if again := ask("др пеппер газировка"); !again.OK || again.Food.Kcal != 43 {
			t.Fatalf("the late answer is lost: %+v", again)
		}
	}
	if brands.asked != 2 {
		t.Errorf("%d searches", brands.asked)
	}
}

func TestACorrectionOfOneRowChecksTheOthersToo(t *testing.T) {
	const record = "7d4c50f7-c9dc-52c5-977f-1738a14b17fe"
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/open") {
			_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": models.OpenEstimate{Record: record, Lines: []models.MealLine{{Name: "капучино", Grams: 93}}}})
			return
		}
		_ = json.NewEncoder(w).Encode(models.MealRevision{Record: record, Answer: "2753 ккал", Card: "card"})
	}))
	t.Cleanup(core.Close)
	tool := NewStatic()
	const words = "капучино 0.3, протеин 45 белка"
	FormScope{Core: coreclient.New(core.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, CheckMeal: func(_ context.Context, draft models.MealDraft) (models.MealFaults, error) {
		return models.MealFaults{Wrong: []string{draft.Lines[0].Name + ": сказал 0.3, записано 93 г"}}, nil
	}}.addMeal(tool)
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"протеин","amount":"45 белка"}]}`))
	if err != nil || !strings.Contains(out, "still_wrong") || !strings.Contains(out, "капучино") {
		t.Errorf("the other rows were not checked: %v, %s", err, out)
	}
}

func TestARowAgreedWithHisWordsIsNotReworkedInTheSameTurn(t *testing.T) {
	const record = "7d4c50f7-c9dc-52c5-977f-1738a14b17fe"
	revisions := 0
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lines := []models.MealLine{{Name: "картофель фри", Flags: []string{"маленькая"}, Grams: 105, Kcal: 282, Basis: "обычная порция, 105 г"}}
		switch {
		case strings.HasSuffix(r.URL.Path, "/draft"):
			_ = json.NewEncoder(w).Encode(models.MealDraft{Lines: lines})
		case strings.HasSuffix(r.URL.Path, "/open"):
			_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": models.OpenEstimate{Record: record, Lines: lines}})
		case strings.Contains(r.URL.Path, "/forms/"):
			_ = json.NewEncoder(w).Encode(models.FormCard{ID: uuid.New(), Kind: "meal", Text: "card", Answer: "282 ккал"})
		default:
			revisions++
			_ = json.NewEncoder(w).Encode(models.MealRevision{Record: record, Answer: "200 ккал", Card: "card"})
		}
	}))
	t.Cleanup(core.Close)
	tool := NewStatic()
	const words = "маленькая картошка фри"
	FormScope{Core: coreclient.New(core.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, CheckMeal: func(context.Context, models.MealDraft) (models.MealFaults, error) {
		return models.MealFaults{}, nil
	}}.addMeal(tool)
	out, err := logMeal(t, tool, `{"items":[{"name":"картофель фри","english":"french fries","amount":"маленькая","group":"refined_grains"}]}`)
	if err != nil || !strings.Contains(out, "обычная порция, 105 г") || !strings.Contains(out, "учтено: маленькая") {
		t.Fatalf("the reply must be written from the rows: %v, %s", err, out)
	}
	for args, want := range map[string]int{
		`{"items":[{"name":"картофель фри","generic":"картофель жареный"}]}`:                    0,
		`{"meal":"#7d4c50f7","items":[{"name":"картофель фри","generic":"картофель жареный"}]}`: 0,
		`{"meal":"0000aaaa","items":[{"name":"пирог","amount":"маленькая"}]}`:                   1,
		`{"verdict":"lower"}`: 1,
	} {
		revisions = 0
		if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(args)); err != nil || revisions != want {
			t.Errorf("%s: %d revisions, want %d, %v", args, revisions, want, err)
		}
	}
}

func TestAnUnfoundBrandOfAnOrdinaryFoodNeedsNoSecondCall(t *testing.T) {
	core := &draftCore{}
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	const words = "Хардис кетчуп"
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, Brands: &slowBrands{}}.addMeal(tool)
	out, err := logMeal(t, tool, `{"items":[{"name":"кетчуп","english":"ketchup","amount":"","brand":"Hardee's","brand_said":"Хардис","group":"sauces"}]}`)
	if err != nil || core.opened != 1 || !strings.Contains(out, "взят состав обычного: кетчуп") {
		t.Errorf("%v, opened %d, %s", err, core.opened, out)
	}
}

func TestASettledCompositionIsNotSwappedForAnotherFood(t *testing.T) {
	const record = "7d4c50f7-c9dc-52c5-977f-1738a14b17fe"
	revisions := 0
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/open") {
			_ = json.NewEncoder(w).Encode(map[string]any{"found": false})
			return
		}
		revisions++
		_ = json.NewEncoder(w).Encode(models.MealRevision{Record: record, Answer: "133 ккал", Card: "card"})
	}))
	t.Cleanup(core.Close)
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := json.Marshal(map[string]any{"items": []map[string]any{{"name": "капучино", "grams": 309, "basis": "300 мл; состав из базы блюд: капучино"}}})
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": record, "kind": "meal", "data": json.RawMessage(data)}})
	}))
	t.Cleanup(tasks.Close)
	for words, want := range map[string]int{"капучино 0.3": 0, "капучино 0.3, вернее это был латте": 1} {
		revisions = 0
		tool := NewStatic()
		FormScope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, Now: time.Now}.addMeal(tool)
		_, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"капучино","generic":"латте"}]}`))
		if revisions != want || (err == nil) != (want == 1) {
			t.Errorf("%s: %d revisions, %v", words, revisions, err)
		}
	}
}
