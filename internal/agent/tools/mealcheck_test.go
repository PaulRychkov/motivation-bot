package tools

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type draftCore struct {
	drafts  int
	opened  int
	refused bool
	beside  []models.DayMeal
	known   map[string]models.KnownDish
	taken   []models.MealReport
}

func (d *draftCore) lines(items []models.MealItem) []models.MealLine {
	out := linesOf(items)
	for i := range out {
		if known, ok := d.known[out[i].Name]; ok {
			out[i].Known = &known
		}
	}
	return out
}

func (d *draftCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	var in models.FormOpening
	_ = json.NewDecoder(r.Body).Decode(&in)
	switch {
	case strings.HasSuffix(r.URL.Path, "/draft") && d.refused:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid","message":"так не бывает: 525 г белка"}}`))
	case strings.HasSuffix(r.URL.Path, "/draft"):
		d.drafts++
		reply(models.MealDraft{Date: "2026-12-14", Lines: d.lines(in.Meal.Items), Beside: d.beside})
	case strings.HasSuffix(r.URL.Path, "/open"):
		open := models.OpenEstimate{Record: "2b3c4d5e-0000-4000-8000-000000000000", Date: "2026-12-14", Lines: []models.MealLine{{Name: "протеин", Grams: 45, Kcal: 170, Protein: 35}}, Beside: d.beside}
		reply(map[string]any{"found": len(d.beside) > 0, "estimate": open})
	default:
		d.opened++
		d.taken = append(d.taken, *in.Meal)
		reply(models.FormCard{ID: uuid.New(), Kind: "meal", Text: "card", Answer: "200 ккал"})
	}
}

func scopeOn(t *testing.T, core http.Handler, scope FormScope) *Static {
	t.Helper()
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	scope.Core, scope.ChatID, scope.Desk = coreclient.New(srv.URL), 7, &Desk{}
	scope.addMeal(tool)
	return tool
}

func checkedTool(t *testing.T, core *draftCore, check func(context.Context, models.MealDraft) (models.FoodCheck, error)) *Static {
	t.Helper()
	const words = "протеин 45 белка"
	return scopeOn(t, core, FormScope{Said: words, Asked: words, CheckMeal: check})
}

type appraiser struct {
	sheets []appraise.Sheet
	give   func(row appraise.Row) appraise.Portion
	refuse int
}

func (a *appraiser) appraise(_ context.Context, sheet appraise.Sheet) ([]appraise.Portion, error) {
	a.sheets = append(a.sheets, sheet)
	if len(a.sheets) <= a.refuse {
		return nil, errors.New("нет ответа")
	}
	out := make([]appraise.Portion, len(sheet.Rows))
	for i, row := range sheet.Rows {
		out[i] = appraise.Portion{Appraisal: models.Appraisal{Grams: 100, Kcal: 200, Why: "обычная порция"}}
		if a.give != nil {
			out[i] = a.give(row)
		}
	}
	return out, nil
}

const proteinMeal = `{"items":[{"name":"протеин","english":"whey protein powder","amount":"45 белка","group":"other"}]}`

func TestAListThatDisagreesWithHisWordsIsNotRecorded(t *testing.T) {
	core := &draftCore{}
	var saw string
	tool := checkedTool(t, core, func(_ context.Context, draft models.MealDraft) (models.FoodCheck, error) {
		saw = draft.Lines[0].Name
		return models.FoodCheck{Wrong: []string{"кетчупа нет в списке"}}, nil
	})
	for range len(listRounds) {
		if _, err := logMeal(t, tool, proteinMeal); err == nil || !strings.Contains(err.Error(), "кетчупа нет") || core.opened != 0 {
			t.Fatalf("a wrong list was recorded: %v, opened %d", err, core.opened)
		}
	}
	if saw != "протеин" {
		t.Errorf("the check saw %q", saw)
	}
	out, err := logMeal(t, tool, proteinMeal)
	if err != nil || core.opened != 1 || !strings.Contains(out, "doubts") {
		t.Errorf("after the retries the doubt must be told: %v, opened %d, %s", err, core.opened, out)
	}
}

func TestAMarkHeWroteIsSearchedWithoutAnotherRound(t *testing.T) {
	core, brands := &draftCore{}, &oneBrand{}
	const words = "Стакан фанты\nЧокобой\n0.5 бар жоми\nМилка вафли"
	var checked models.MealDraft
	read := []models.FoodWords{
		{Words: "Стакан фанты", Food: "фанта", Brand: "Фанта"},
		{Words: "Чокобой", Food: "печенье Чокобой", Brand: "Чокобой"},
		{Words: "0.5 бар жоми", Odd: "бар жоми: опечатка", Food: "вода Боржоми", Amount: "0.5", Brand: "Боржоми", Drink: true},
		{Words: "Милка вафли", Food: "вафли", Brand: "Милка"},
	}
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Brands: brands,
		ReadFood: func(context.Context) []models.FoodWords { return read },
		CheckMeal: func(_ context.Context, draft models.MealDraft) (models.FoodCheck, error) {
			checked = draft
			return models.FoodCheck{Wrong: []string{"капучино лишнее"}}, nil
		},
	})
	_, err := logMeal(t, tool, `{"items":[{"name":"фанта","amount":"стакан","group":"drinks"},{"name":"печенье Чокобой","amount":"","group":"sweets"},{"name":"капучино","amount":"0.5 бар жоми","group":"drinks"},{"name":"вафли","amount":"","group":"sweets"}]}`)
	if err == nil || !strings.Contains(err.Error(), "«0.5 бар жоми» — вода Боржоми [количество: 0.5] [марка: Боржоми]; бар жоми: опечатка") {
		t.Errorf("the refusal does not say how his words are read: %v", err)
	}
	if saw := checked.Lines[2]; saw.Name != "вода Боржоми" || saw.Said != "0.5" {
		t.Errorf("a phrase that was not understood kept the name of another food: %+v", saw)
	}
	var asked []string
	for _, q := range brands.asked {
		asked = append(asked, q.Said)
	}
	if !slices.Equal(asked, []string{"фанты", "чокобой", "бар жоми", "милка"}) {
		t.Errorf("searched %+v", brands.asked)
	}
}

func TestAFoodLeftOutOfTheListIsAddedWithoutAnotherRound(t *testing.T) {
	core, asked := &draftCore{}, &appraiser{}
	brands := &brandShelf{found: map[string]brand.Found{"Сникерс": {OK: true, Food: models.BrandFood{Title: "Snickers", Kcal: 480, Fat: 24, Carbs: 60, Protein: 8, PieceGrams: 50, Source: "https://shop.example/bar"}}}}
	const words = "Суп\nсникерс, мёд 10г\nЧай"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Brands: brands, Appraise: asked.appraise,
		CheckMeal: func(context.Context, models.MealDraft) (models.FoodCheck, error) {
			return models.FoodCheck{Missed: []models.MissedFood{
				{FoodWords: models.FoodWords{Words: "сникерс", Food: "батончик Сникерс", Brand: "Сникерс"}, After: 1},
				{FoodWords: models.FoodWords{Words: "мёд 10г", Food: "мёд", Amount: "10г"}, After: 1},
			}}, nil
		},
	})
	if _, err := logMeal(t, tool, `{"items":[{"name":"суп","amount":"","group":"ready_dishes"},{"name":"чай","amount":"","group":"drinks"}]}`); err != nil {
		t.Fatal(err)
	}
	items := core.taken[0].Items
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	if !slices.Equal(names, []string{"суп", "батончик Сникерс", "мёд", "чай"}) {
		t.Fatalf("recorded %q", names)
	}
	if items[1].Label.Source != "https://shop.example/bar" || items[2].Amount != "10г" || items[1].Appraisal == nil || items[2].Appraisal == nil {
		t.Errorf("the added rows are %+v and %+v", items[1], items[2])
	}
	if len(asked.sheets) != 2 || len(asked.sheets[1].Rows) != 2 || asked.sheets[1].Rows[1].Told.Grams != 10 {
		t.Errorf("appraised %+v", asked.sheets)
	}
}

func TestANameThatIsNotAFoodIsSearchedEvenWhenNobodyCalledItAMark(t *testing.T) {
	core, brands, asked := &draftCore{}, &oneBrand{}, &appraiser{}
	const words = "Кремобон, плов, 2 баурсака\nборщь со сметаной"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Brands: brands, Appraise: asked.appraise,
		ReadFood: func(context.Context) []models.FoodWords {
			return []models.FoodWords{{Words: "Кремобон", Food: "Кремобон"}, {Words: "плов", Food: "плов"}}
		},
	})
	if _, err := logMeal(t, tool, `{"items":[{"name":"Кремобон","amount":""},{"name":"плов","amount":""},{"name":"баурсаки","amount":"2"},{"name":"борщь со сметаной","amount":""}]}`); err != nil {
		t.Fatal(err)
	}
	if len(brands.asked) != 1 || brands.asked[0].Said != "кремобон" || brands.asked[0].Brand != "кремобон" {
		t.Errorf("searched %+v", brands.asked)
	}
	if got := core.taken[0].Items[0].Brand; got != "кремобон" {
		t.Errorf("the mark is recorded as %q", got)
	}
}

func TestAMarkIsSearchedByTheWordHeWrote(t *testing.T) {
	core, brands := &draftCore{}, &oneBrand{}
	tool := scopeOn(t, core, FormScope{Said: "0.3 др пеппер", Asked: "0.3 др пеппер", Brands: brands})
	if _, err := logMeal(t, tool, `{"items":[{"name":"доктор пеппер","amount":"0.3","brand":"Dr Pepper","brand_said":"0.3 Доктор Пеппер","group":"drinks"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(brands.asked) != 1 || brands.asked[0].Said != "пеппер" || core.taken[0].Items[0].Amount != "0.3" {
		t.Errorf("searched %+v, recorded %+v", brands.asked, core.taken[0].Items)
	}
}

func TestAnInventedMarkDoesNotReachTheRecord(t *testing.T) {
	core, asked := &draftCore{}, &appraiser{}
	brands := &brandShelf{found: map[string]brand.Found{"Costa Coffee": {Err: brand.ErrNotBrand}}}
	tool := scopeOn(t, core, FormScope{Said: "Капучино 0.3", Asked: "Капучино 0.3", Appraise: asked.appraise, Brands: brands})
	if _, err := logMeal(t, tool, `{"items":[{"name":"капучино","amount":"0.3","brand":"Costa Coffee","brand_said":"Капучино","group":"dairy"}]}`); err != nil {
		t.Fatal(err)
	}
	if got := core.taken[0].Items[0].Brand; got != "" {
		t.Errorf("the invented mark %q was recorded", got)
	}
	if row := asked.sheets[0].Rows[0]; row.Brand != "" || row.Web || row.Told.ML != 300 {
		t.Errorf("the row of the sheet %+v", row)
	}
}

func TestAnImpossibleMealStopsBeforeTheRecord(t *testing.T) {
	core := &draftCore{refused: true}
	tool := checkedTool(t, core, func(context.Context, models.MealDraft) (models.FoodCheck, error) { return models.FoodCheck{}, nil })
	if _, err := logMeal(t, tool, proteinMeal); err == nil || !strings.Contains(err.Error(), "525") || core.opened != 0 {
		t.Errorf("an impossible meal was recorded: %v, opened %d", err, core.opened)
	}
}

func TestTheWholeMealIsAppraisedByHisWordsPagesAndEarlierRecords(t *testing.T) {
	core := &draftCore{known: map[string]models.KnownDish{"сырники": {Date: "2026-12-20", Said: "порция", Grams: 150, Kcal: 330, Judged: true}}}
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		if row.Web {
			return appraise.Portion{Appraisal: models.Appraisal{Grams: 90, Kcal: 400, Why: "из меню", Source: "https://cafe.example"}, Plain: "круассан с миндалём"}
		}
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 45, Kcal: 480, Why: "полпачки"}, Plain: "чипсы"}
	}}
	const words = "Сегодня\nПолпачки крокко сырных\nСырники порция\nКруасан миндальный из кофейни"
	brands := &brandShelf{found: map[string]brand.Found{"Krokko": {OK: true, Food: models.BrandFood{Title: "Krokko cheese", Kcal: 480, Protein: 6, Fat: 24, Carbs: 60, PackGrams: 90, Source: "https://krokko.example"}}}}
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Earlier: "вчера ел суп", Appraise: asked.appraise, Brands: brands})
	_, err := logMeal(t, tool, `{"items":[{"name":"чипсы сырные","amount":"полпачки","brand":"Krokko","brand_said":"крокко","group":"other"},{"name":"сырники","amount":"порция","group":"dairy"},{"name":"круассан миндальный","amount":"","cafe":true,"group":"refined_grains"}]}`)
	if err != nil || core.opened != 1 || len(asked.sheets) != 1 {
		t.Fatalf("%v, opened %d, appraised %d times", err, core.opened, len(asked.sheets))
	}
	sheet := asked.sheets[0]
	if sheet.Said != words || sheet.Earlier != "вчера ел суп" || len(sheet.Rows) != 3 {
		t.Fatalf("the sheet %+v", sheet)
	}
	contains(t, strings.Join(sheet.Rows[0].Facts, "\n"), "Krokko cheese", "480 ккал", "упаковка 90 г", "https://krokko.example")
	contains(t, strings.Join(sheet.Rows[1].Facts, "\n"), "прежняя оценка той же еды", "150 г, 330 ккал", "«порция»", "поправил или подтвердил")
	if sheet.Rows[0].Web || sheet.Rows[1].Web || !sheet.Rows[2].Web {
		t.Errorf("only food of a café without a page is searched: %+v", sheet.Rows)
	}
	items := core.taken[0].Items
	if items[0].Appraisal == nil || items[0].Appraisal.Grams != 45 || items[0].Generic != "" || items[2].Appraisal.Source != "https://cafe.example" {
		t.Errorf("the appraisal did not reach the record: %+v", items)
	}
}

func TestAMealWithoutAnAppraisalIsNotRecordedAtOnce(t *testing.T) {
	core, asked := &draftCore{}, &appraiser{refuse: 10}
	tool := scopeOn(t, core, FormScope{Said: "суп", Asked: "суп", Appraise: asked.appraise})
	const soup = `{"items":[{"name":"суп","amount":"","group":"ready_dishes"}]}`
	for range len(appraisalRounds) {
		if _, err := logMeal(t, tool, soup); err == nil || err.Error() != appraisalFailed || core.opened != 0 {
			t.Fatalf("recorded without an appraisal: %v, opened %d", err, core.opened)
		}
	}
	out, err := logMeal(t, tool, soup)
	if err != nil || core.opened != 1 || !strings.Contains(out, notAppraised) {
		t.Errorf("the usual portion must be told: %v, opened %d, %s", err, core.opened, out)
	}
}

func TestRewritingOneLineDoesNotEraseTheRest(t *testing.T) {
	id := uuid.NewString()
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record := `{"id":"` + id + `","date":"2026-12-22","data":{"title":"Еда","items":[{"name":"протеин","grams":45,"nutrients":{"kcal":170}},{"name":"лапша со вкусом сыра","grams":200,"nutrients":{"kcal":500}}]}}`
		if !strings.HasSuffix(r.URL.Path, id) {
			record = "[" + record + "]"
		}
		_, _ = w.Write([]byte(record))
	}))
	t.Cleanup(tasks.Close)
	core := &draftCore{}
	tool := scopeOn(t, core, FormScope{Tasks: tasks.URL, Now: time.Now})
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
		{"0.3 др Пеппер", "0.3", "др Пеппер", "0.3"}, {"40г доритос", "", "доритос", "40г"}, {"0,3 л колы", "", "колы", "0,3 л"}, {"7 days батончик", "", "7 days батончик", ""},
	} {
		if name, amount := figureOutOfName(tc[0], tc[1], ""); name != tc[2] || amount != tc[3] {
			t.Errorf("%q + %q: %q + %q", tc[0], tc[1], name, amount)
		}
	}
}

func TestAnUnfoundBrandIsAppraisedAsAnOrdinaryProductAndTold(t *testing.T) {
	core := &draftCore{}
	asked := &appraiser{give: func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 160, Kcal: 270}, Plain: "бургер с говядиной"}
	}}
	const words = "Хардис бургер залапеньо"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Brands: &slowBrands{}, Appraise: asked.appraise})
	out, err := logMeal(t, tool, `{"items":[{"name":"бургер залапеньо","english":"burger","amount":"","brand":"Hardee's","brand_said":"Хардис","group":"ready_dishes"}]}`)
	if err != nil || core.opened != 1 || !asked.sheets[0].Rows[0].Web {
		t.Fatalf("%v, opened %d, sheet %+v", err, core.opened, asked.sheets)
	}
	contains(t, out, "brands_not_found", brandAbsent, "оценено как обычный продукт: бургер с говядиной")
	if got := core.taken[0].Items[0]; got.Generic != "бургер с говядиной" || got.Brand == "" {
		t.Errorf("recorded %+v", got)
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

const (
	judgedID   = "7d4c50f7-c9dc-52c5-977f-1738a14b17fe"
	judgedRef  = "7d4c50f7"
	coffeeLine = "капучино"
)

type judgedCore struct {
	open models.OpenEstimate
	sent []models.MealRevise
}

func (c *judgedCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/open") {
		_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": c.open})
		return
	}
	var in models.MealRevise
	_ = json.NewDecoder(r.Body).Decode(&in)
	c.sent = append(c.sent, in)
	out := models.MealRevision{Record: c.open.Record, Number: c.open.Number, Answer: "итог", Card: "card"}
	for i, line := range c.open.Lines {
		at := slices.IndexFunc(in.Items, func(it models.MealReviseItem) bool { return it.Name == line.Name })
		if at >= 0 && in.Items[at].Remove {
			continue
		}
		if at >= 0 && in.Items[at].Appraisal != nil {
			line.Grams, line.Kcal = in.Items[at].Appraisal.Grams, in.Items[at].Appraisal.Grams*in.Items[at].Appraisal.Kcal/100
			c.open.Lines[i] = line
		}
		out.Rows = append(out.Rows, models.MealRow{Name: line.Name, Grams: line.Grams, Kcal: line.Kcal})
	}
	_ = json.NewEncoder(w).Encode(out)
}

func judgedDay(made time.Time) *judgedCore {
	return &judgedCore{open: models.OpenEstimate{Record: judgedID, Number: judgedRef, MadeAt: made, Lines: []models.MealLine{
		{Name: "салат цезарь", Grams: 88, Kcal: 112, Appraised: true, Basis: "маленькая порция"},
		{Name: "кекс", Said: "2 маленьких", Grams: 150, Kcal: 402, Appraised: true},
		{Name: coffeeLine, Said: "0.3", Grams: 300, Kcal: 130, Weighed: true, Appraised: true, Basis: "вес из твоих слов"},
		{Name: "круассан миндальный", Grams: 90, Kcal: 305, Cafe: true, Appraised: true},
	}}}
}

func TestAComplaintAboutTheWholeRecordIsAppraisedAnew(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core := judgedDay(made)
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		switch row.Name {
		case "салат цезарь":
			return appraise.Portion{Appraisal: models.Appraisal{Grams: 200, Kcal: 140, Why: "столовская порция"}}
		case "кекс":
			return appraise.Portion{Appraisal: models.Appraisal{Grams: 100, Kcal: 270, Why: "два по 50 г"}}
		}
		return appraise.Portion{Appraisal: models.Appraisal{Grams: row.Was.Grams, Kcal: row.Was.Kcal / row.Was.Grams * 100, Why: "верно"}}
	}}
	const words = "Половина чисел не похожа на правду"
	tool := scopeOn(t, core, FormScope{Said: "Пп Салат цезарь\n" + words, Asked: words, Told: made.Add(2 * time.Minute), Appraise: asked.appraise})
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"verdict":"wrong"}`))
	if err != nil || len(asked.sheets) != 1 || len(core.sent) != 1 {
		t.Fatalf("%v, appraised %d times, sent %+v", err, len(asked.sheets), core.sent)
	}
	sheet := asked.sheets[0]
	if sheet.Said != words || len(sheet.Rows) != 4 || sheet.Rows[0].Was == nil || sheet.Rows[0].Was.Kcal != 112 || sheet.Rows[0].Want != "" || !sheet.Rows[3].Web {
		t.Errorf("the sheet %+v", sheet)
	}
	if sent := core.sent[0]; len(sent.Items) != 2 || sent.Verdict != "" || sent.Items[0].Appraisal.Grams != 200 || sent.Items[1].Appraisal.Grams != 100 {
		t.Errorf("only the rows that moved are rewritten: %+v", sent)
	}
	contains(t, out, "салат цезарь: было 88 г, 112 ккал → стало 200 г, 280 ккал. Почему: столовская порция", "капучино: без изменений, 300 г, 130 ккал. Почему: вес из твоих слов", "круассан миндальный: без изменений, 90 г, 305 ккал. Почему: верно")
}

func TestChangesAreToldAgainstWhatHeSawWhenHeWrote(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	told := made.Add(2 * time.Minute)
	core := judgedDay(made)
	core.open.Verdicts = []models.EstimateVerdict{
		{Verdict: verdictReread, Item: "салат цезарь", Grams: 60, Before: 1010, After: 1000, At: made.Add(time.Minute)},
		{Verdict: verdictReread, Item: "салат цезарь", Grams: 150, Before: 1000, After: 930, At: told.Add(time.Minute)},
		{Verdict: "item", Item: "салат цезарь", Grams: 100, Before: 930, After: 912, At: told.Add(2 * time.Minute)},
		{Verdict: verdictReread, Item: "кекс", Before: 912, After: 949, At: told.Add(2 * time.Minute)},
	}
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: row.Was.Grams, Kcal: row.Was.Kcal / row.Was.Grams * 100, Why: "верно"}}
	}}
	const words = "Половина чисел не похожа на правду"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: told, Appraise: asked.appraise})
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"verdict":"wrong"}`))
	if err != nil || len(core.sent) != 0 {
		t.Fatalf("%v, sent %+v", err, core.sent)
	}
	contains(t, out, "запись уже исправлена", `"before":"1000 ккал"`, "салат цезарь: было 150 г, 200 ккал → стало 88 г, 112 ккал. Почему: маленькая порция",
		"кекс: было 365 ккал → стало 150 г, 402 ккал", "капучино: без изменений, 300 г, 130 ккал")
}

func TestADisputedMarkIsSearchedAgain(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core := judgedDay(made)
	page := models.ProductLabel{Title: "Zorvex", Source: "https://zorvex.example"}
	core.open.Lines = []models.MealLine{
		{Name: "батончик", Said: "1 батончик", Brand: "Zorvex", Label: page, Grams: 40, Kcal: 163, Appraised: true},
		{Name: "лимонад", Said: "стакан", Brand: "Lumino", Label: page, Grams: 250, Kcal: 110, Appraised: true},
		{Name: "печенье", Said: "1 штука", Grams: 20, Kcal: 90, Appraised: true},
	}
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		if strings.Contains(strings.Join(row.Facts, "\n"), "упаковка 32 г") {
			return appraise.Portion{Appraisal: models.Appraisal{Grams: 32, Kcal: 430, Why: "вес с упаковки"}}
		}
		return appraise.Portion{Appraisal: models.Appraisal{Grams: row.Was.Grams, Kcal: row.Was.Kcal / row.Was.Grams * 100, Why: "верно"}}
	}}
	brands := &brandShelf{found: map[string]brand.Found{"Zorvex": {OK: true, Food: models.BrandFood{Title: "Zorvex 32 г", Kcal: 430, Protein: 5, Fat: 20, Carbs: 57, PackGrams: 32, Source: "https://shop.example"}}}}
	const words = "Половина чисел не похожа на правду"
	tool := scopeOn(t, core, FormScope{Said: "Zorvex батончик, стакан Lumino и печенье\n" + words, Asked: words, Told: made.Add(2 * time.Minute), Appraise: asked.appraise, Brands: brands, Place: "Europe/Paris"})
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"verdict":"wrong"}`))
	if err != nil || len(brands.asked) != 2 || brands.asked[0].Place != "Europe/Paris" || len(core.sent) != 1 {
		t.Fatalf("%v, searched %+v, sent %+v", err, brands.asked, core.sent)
	}
	if sent := core.sent[0].Items; len(sent) != 1 || sent[0].Name != "батончик" || sent[0].Label.Pack != 32 || sent[0].Label.Source != "https://shop.example" || sent[0].Appraisal.Grams != 32 {
		t.Errorf("only the product with a new page is rewritten: %+v", sent)
	}
	contains(t, out, "батончик: было 40 г, 163 ккал → стало 32 г, 138 ккал. Почему: вес с упаковки")
}

func TestOnlyThePortionHeCorrectedMoves(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core, asked := judgedDay(made), &appraiser{give: func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 200, Kcal: 268, Why: "порция больше"}}
	}}
	core.open.Lines[1].Per100 = map[string]float64{portion.Kcal: 268, portion.Protein: 7, portion.Fat: 9, portion.Carbs: 38}
	const words = "Кекс был большой"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: made.Add(time.Minute), Appraise: asked.appraise})
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"кекс","amount":"большой"}]}`)); err != nil || len(asked.sheets) != 1 {
		t.Fatalf("%v, appraised %d times", err, len(asked.sheets))
	}
	for _, row := range asked.sheets[0].Rows {
		if (row.Recipe != nil) != (row.Name == "кекс") {
			t.Errorf("%s: the recipe %+v", row.Name, row.Recipe)
		}
	}
	if recipe := asked.sheets[0].Rows[1].Recipe; recipe == nil || recipe.Kcal != 268 || recipe.Protein != 7 {
		t.Errorf("the recorded recipe did not reach the appraiser: %+v", recipe)
	}
}

func TestTheSameFoodInTheSameWordsHasTheSameFigures(t *testing.T) {
	page := models.ProductLabel{Title: "Zorvex", Source: "https://zorvex.example"}
	known := func(said string, grams float64, label models.ProductLabel, flags ...string) models.KnownDish {
		return models.KnownDish{Date: "2026-12-13", Said: said, Grams: grams, Label: label, Flags: flags, Appraisal: &models.Appraisal{Grams: grams, Low: grams - 20, High: grams + 20, Kcal: 160, Protein: 9, Fat: 6, Carbs: 17, Why: "порция столовой"}}
	}
	core := &draftCore{known: map[string]models.KnownDish{
		"сырники": known("порция", 150, models.ProductLabel{}), "кефир": known("0.5", 500, models.ProductLabel{}), "суп": known("порция", 300, models.ProductLabel{}),
		"каша": known("порция", 250, models.ProductLabel{}, "пп"), "Zorvex батончик": known("1 батончик", 40, page),
	}}
	asked := &appraiser{give: func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 77, Kcal: 100, Why: "новая оценка"}}
	}}
	brands := &brandShelf{found: map[string]brand.Found{"Zorvex": {OK: true, Food: models.BrandFood{Title: "Zorvex 32 г", Kcal: 430, Protein: 5, Fat: 20, Carbs: 57, PackGrams: 32, Source: "https://shop.example"}}}}
	const words = "Сырники порция, кефир 200 мл, суп немного, каша порция, Zorvex 1 батончик"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Appraise: asked.appraise, Brands: brands})
	_, err := logMeal(t, tool, `{"items":[{"name":"сырники","amount":"порция","group":"dairy"},{"name":"кефир","amount":"200 мл","group":"dairy"},{"name":"суп","amount":"немного","group":"ready_dishes"},{"name":"каша","amount":"порция","group":"ready_dishes"},{"name":"батончик","amount":"1 батончик","brand":"Zorvex","brand_said":"Zorvex","group":"sweets"}]}`)
	if err != nil || len(asked.sheets) != 1 || len(core.taken) != 1 {
		t.Fatalf("%v, appraised %d times, recorded %d", err, len(asked.sheets), len(core.taken))
	}
	var rows []string
	for _, row := range asked.sheets[0].Rows {
		rows = append(rows, row.Name)
	}
	if got := strings.Join(rows, ", "); got != "суп, каша, Zorvex батончик" {
		t.Errorf("appraised again: %s", got)
	}
	items := core.taken[0].Items
	if got := items[0].Appraisal; got == nil || *got != *core.known["сырники"].Appraisal {
		t.Errorf("the same words gave other figures: %+v", got)
	}
	if got := items[1].Appraisal; got == nil || math.Abs(got.Grams-206) > 6 || got.Kcal != 160 || !got.Weighed || !strings.Contains(got.Why, "состав как в записи") {
		t.Errorf("another volume of the same drink: %+v", got)
	}
	for _, i := range []int{2, 3, 4} {
		if got := items[i].Appraisal; got == nil || got.Grams != 77 {
			t.Errorf("%s keeps the old figures: %+v", items[i].Name, got)
		}
	}
}

func TestNumbersOfTheTablesAreAppraisedFromScratch(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core := judgedDay(made)
	for i := range core.open.Lines {
		core.open.Lines[i].Appraised = i == 0
	}
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		if row.Was.Kcal > 0 {
			return appraise.Portion{Appraisal: models.Appraisal{Grams: row.Was.Grams, Kcal: row.Was.Kcal / row.Was.Grams * 100, Why: "верно"}}
		}
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 100, Kcal: 350, Why: "оценено заново"}}
	}}
	const words = "Половина чисел не похожа на правду"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: made.Add(2 * time.Minute), Appraise: asked.appraise})
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"verdict":"wrong"}`)); err != nil || len(core.sent) != 1 {
		t.Fatalf("%v, sent %+v", err, core.sent)
	}
	if rows := asked.sheets[0].Rows; rows[0].Was.Kcal != 112 || rows[3].Was == nil || rows[3].Was.Kcal != 0 {
		t.Errorf("the appraiser must not lean on the numbers of the tables: %+v", rows)
	}
	if sent := core.sent[0].Items; len(sent) != 3 || sent[2].Name != "круассан миндальный" || sent[2].Appraisal.Why != "оценено заново" {
		t.Errorf("a row near the old number must still get its own appraisal: %+v", sent)
	}
}

func TestADirectionHeNamedReachesTheAppraiser(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core, asked := judgedDay(made), &appraiser{}
	const words = "кекс сильно завышен, а салата было больше"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: made.Add(time.Minute), Appraise: asked.appraise})
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"кекс","verdict":"make_less"},{"name":"салат","verdict":"make_more"}]}`)); err != nil {
		t.Fatal(err)
	}
	rows := asked.sheets[0].Rows
	if rows[0].Want != appraise.Higher || rows[1].Want != appraise.Lower || rows[2].Want != "" {
		t.Errorf("directions %+v", rows)
	}
	if len(core.sent) != 1 || len(core.sent[0].Items) != 2 {
		t.Errorf("rows he did not name were touched: %+v", core.sent)
	}
}

func TestOneMessageDoesNotMoveTheRecordThereAndBack(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	const words = "Насчитал лишнего, а вот салата было больше"
	told := made.Add(time.Minute)
	for _, tc := range []struct {
		args, want string
		before     float64
		at         time.Time
	}{
		{`{"verdict":"make_more"}`, "вся запись: по этим словам Павла уже уменьшено на 60 ккал", 172, told.Add(time.Second)},
		{`{"items":[{"name":"салат цезарь","verdict":"make_more"}]}`, "", 172, told.Add(time.Second)},
		{`{"items":[{"name":"салат цезарь","verdict":"make_less"}]}`, "салат цезарь: по этим словам Павла уже увеличено", 52, told.Add(time.Second)},
		{`{"verdict":"make_less"}`, "", 52, told.Add(time.Second)},
		{`{"verdict":"make_more"}`, "", 172, made},
		{`{"verdict":"make_more"}`, "", 52, told.Add(time.Second)},
	} {
		core, asked := judgedDay(made), &appraiser{}
		core.open.Verdicts = []models.EstimateVerdict{{Verdict: verdictReread, Item: "салат цезарь", Before: tc.before, After: 112, At: tc.at}}
		tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: told, Appraise: asked.appraise, ReadWays: func(context.Context) models.MealWays {
			return models.MealWays{All: models.WayLess, Foods: []models.FoodWay{{Food: "салат", Way: models.WayMore}}}
		}})
		_, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(tc.args))
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || len(core.sent) != 0) {
			t.Errorf("%s after %.0f → 112: %v, sent %+v", tc.args, tc.before, err, core.sent)
		}
	}
}

func TestNumbersHeHasNotSeenAreNotJudged(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core, asked := judgedDay(made), &appraiser{}
	const words = "капучино 0.3, кекс 2 маленьких"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: made.Add(-time.Minute), Appraise: asked.appraise})
	for _, args := range []string{`{"verdict":"wrong"}`, `{"items":[{"name":"кекс","verdict":"lower"}]}`} {
		if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(args)); err == nil || err.Error() != unseenRecord || len(core.sent) != 0 {
			t.Errorf("%s: the bot judged its own record for him: %v", args, err)
		}
	}
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"кекс","amount":"2 маленьких"}]}`)); err != nil || len(core.sent) != 1 {
		t.Errorf("his own words must be read again: %v", err)
	}
}

func TestOneMessageIsAppraisedAtMostTwice(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core, asked := judgedDay(made), &appraiser{}
	told := made.Add(time.Minute)
	core.open.Verdicts = []models.EstimateVerdict{{Verdict: verdictReread, Item: "салат цезарь", At: made}, {Verdict: verdictReread, Item: "салат цезарь", At: made}}
	for i := range rereadsMost {
		core.open.Verdicts = append(core.open.Verdicts, models.EstimateVerdict{Verdict: verdictReread, Item: "кекс", At: told.Add(time.Duration(i+1) * time.Minute)})
	}
	tool := scopeOn(t, core, FormScope{Said: "кекс завышен", Asked: "кекс завышен", Told: told, Appraise: asked.appraise})
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"кекс","verdict":"lower"}]}`)); err == nil || !strings.Contains(err.Error(), "уже пересчитано") || len(asked.sheets) != 0 {
		t.Errorf("one complaint moves a row without end: %v", err)
	}
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"салат","verdict":"lower"}]}`)); err != nil {
		t.Errorf("another row is still open: %v", err)
	}
}

func TestAnAppraisalThatRepeatsItselfLeavesTheRecordAlone(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core := judgedDay(made)
	asked := &appraiser{give: func(row appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: row.Was.Grams, Kcal: row.Was.Kcal / row.Was.Grams * 100, Why: "порция «" + row.Name + "»"}}
	}}
	tool := scopeOn(t, core, FormScope{Said: "бред", Asked: "бред", Told: made.Add(time.Minute), Appraise: asked.appraise})
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"verdict":"wrong"}`))
	if err != nil || len(core.sent) != 0 {
		t.Fatalf("%v, sent %+v", err, core.sent)
	}
	contains(t, out, "запись не изменилась", "порция «кекс»")
}

func TestARowIsRemovedAndCorrectedWithoutTouchingTheRest(t *testing.T) {
	made := time.Date(2026, 12, 25, 18, 51, 0, 0, time.UTC)
	core, asked := judgedDay(made), &appraiser{}
	const words = "кекса не было, а салата было 250 г"
	tool := scopeOn(t, core, FormScope{Said: words, Asked: words, Told: made.Add(time.Minute), Appraise: asked.appraise})
	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"кекс","remove":true},{"name":"салат","grams":250}]}`))
	if err != nil || len(core.sent) != 1 || !core.sent[0].Items[0].Remove || core.sent[0].Items[1].Grams != 250 || len(asked.sheets) != 0 {
		t.Fatalf("%v, sent %+v, appraised %d", err, core.sent, len(asked.sheets))
	}
	contains(t, out, "кекс: убрано, было 150 г, 402 ккал")
}
