package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const listedDay = "Вчера я ел\n\n7 days батончик\n\nПп пирог кекс с орехами\n\nКапучино 0.3+Круасан миндальный\n\n0.3 др Пеппер\n\nДоритос 20г\n\nПротеин 40г+клетчатка столовая ложка + креатин 5г"

type brandsByName map[string]models.BrandFood

func (b brandsByName) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	for i, q := range queries {
		food, ok := b[q.Brand]
		out[i] = brand.Found{Food: food, OK: ok}
	}
	return out
}

var listedBrands = brandsByName{
	"7Days":     {Title: "7 Days Cake Bar 32 g", Kcal: 433, Protein: 6, Fat: 20, Carbs: 56, PackGrams: 32, Source: "https://shop.example/7days"},
	"Dr Pepper": {Title: "Dr Pepper Original", Kcal: 42, Carbs: 10.6, PackGrams: 330, Source: "https://shop.example/pepper"},
	"Doritos":   {Title: "Doritos", Kcal: 505, Protein: 7, Fat: 25, Carbs: 62, PackGrams: 100, Source: "https://shop.example/doritos"},
}

type drinkOnlyCatalogue struct{}

func (drinkOnlyCatalogue) Search(_ context.Context, query string, _ int) ([]portion.Food, error) {
	if query != "протеин" {
		return nil, nil
	}
	return []portion.Food{{ID: "protein-water", Name: "Протеин на воде", Match: 0.99, Per100: portion.Nutrients{"kcal": 42, "protein": 7.3, "fat": 0.6, "carbs": 2, "water": 89.7}}}, nil
}

func modelRead(t *testing.T, said, args string) []models.MealItem {
	t.Helper()
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: said, Asked: said, Brands: listedBrands}.addMeal(tool)
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	return forms.meals()[0].Items
}

func weighed(t *testing.T, items []models.MealItem) []portion.Item {
	t.Helper()
	tables, err := portion.DefaultTables()
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]portion.Line, 0, len(items))
	for _, it := range items {
		lines = append(lines, portion.Line{
			Name: it.Name, English: it.English, Brand: it.Brand, Amount: it.Amount, Addition: it.Addition, Label: portion.Label(it.Label), Grams: it.Grams, Group: it.Group, State: it.State,
			Flags: it.Flags, Per100: portion.Nutrients(it.Per100), PieceGuess: it.PieceG,
		})
	}
	estimator := &portion.Estimator{Tables: tables, Foods: drinkOnlyCatalogue{}}
	return estimator.Estimate(context.Background(), tables.SplitAll(lines)).Items
}

func named(t *testing.T, items []portion.Item, part string) portion.Item {
	t.Helper()
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Name), part) {
			return it
		}
	}
	t.Fatalf("no item %q among %+v", part, items)
	return portion.Item{}
}

var modelReadings = map[string]string{
	"как было в жизни": `{"items":[
		{"name":"батончик 7 Days","english":"croissant bar","amount":"1","brand":"7Days","brand_said":"7 days","group":"sweets","state":"baked"},
		{"name":"пп пирог-кекс с орехами","english":"protein cake with nuts","amount":"1","flags":["пп"],"group":"sweets","state":"baked"},
		{"name":"капучино","english":"cappuccino","amount":"0.3","group":"drinks"},
		{"name":"круассан миндальный","english":"almond croissant","amount":"1","group":"refined_grains","state":"baked"},
		{"name":"Dr Pepper","english":"Dr Pepper","amount":"0.3","brand":"Dr Pepper","brand_said":"др Пеппер","group":"drinks"},
		{"name":"чипсы Doritos","english":"tortilla chips","amount":"20г","brand":"Doritos","brand_said":"Доритос","group":"other"},
		{"name":"протеин","english":"protein powder shake","amount":"40г","group":"other"},
		{"name":"псиллиум","english":"psyllium husk fiber","amount":"1 столовая ложка","addition":true,"group":"other"},
		{"name":"креатин моногидрат","english":"creatine monohydrate","amount":"5г","addition":true,"group":"other"}]}`,
	"без количеств": `{"items":[
		{"name":"батончик 7 Days","english":"cake bar","amount":"","brand":"7Days","brand_said":"7 days","group":"sweets"},
		{"name":"пп пирог-кекс с орехами","english":"nut cake","amount":"","group":"sweets","state":"baked"},
		{"name":"капучино","english":"cappuccino","amount":"0.3","group":"drinks"},
		{"name":"круассан миндальный","english":"almond croissant","amount":"","group":"refined_grains"},
		{"name":"Dr Pepper","english":"Dr Pepper","amount":"0.3","brand":"Dr Pepper","brand_said":"др Пеппер","group":"drinks"},
		{"name":"чипсы Doritos","english":"tortilla chips","amount":"20г","brand":"Doritos","brand_said":"Доритос","group":"other"},
		{"name":"протеин","english":"whey protein","amount":"40г","group":"other"},
		{"name":"клетчатка","english":"fiber","amount":"столовая ложка","group":"other"},
		{"name":"креатин","english":"creatine","amount":"5г","group":"other"}]}`,
	"штуки и другие группы": `{"items":[
		{"name":"батончик 7 Days","english":"bar","amount":"1 шт","brand":"7Days","brand_said":"7 days","group":"sweets"},
		{"name":"пирог-кекс пп с орехами","english":"diet pie","amount":"1 шт","group":"ready_dishes"},
		{"name":"капучино","english":"cappuccino","amount":"0.3 л","group":"drinks"},
		{"name":"круассан миндальный","english":"almond croissant","amount":"1 штука","group":"sweets"},
		{"name":"Dr Pepper","english":"Dr Pepper","amount":"0.3 л","brand":"Dr Pepper","brand_said":"др Пеппер","group":"drinks"},
		{"name":"чипсы Doritos","english":"chips","amount":"20 г","brand":"Doritos","brand_said":"Доритос","group":"other"},
		{"name":"протеин","english":"protein shake","amount":"40 г","group":"drinks"},
		{"name":"клетчатка","english":"dietary fiber","amount":"1 ст. л.","addition":true,"group":"other"},
		{"name":"креатин","english":"creatine","amount":"5 г","addition":true,"group":"other"}]}`,
	"другие названия": `{"items":[
		{"name":"7 Days батончик","english":"croissant","amount":"одна","brand":"7Days","brand_said":"7 days","group":"refined_grains"},
		{"name":"кекс с орехами","english":"cake","amount":"один","group":"other"},
		{"name":"капучино","english":"cappuccino","amount":"0.3","group":"dairy"},
		{"name":"миндальный круассан","english":"croissant","amount":"1 порция","group":"refined_grains"},
		{"name":"газировка Dr Pepper","english":"soda","amount":"0.3","brand":"Dr Pepper","brand_said":"др Пеппер","group":"drinks"},
		{"name":"Doritos","english":"corn chips","amount":"20г","brand":"Doritos","brand_said":"Доритос","group":"other"},
		{"name":"сывороточный протеин","english":"whey","amount":"40г","group":"dairy"},
		{"name":"клетчатка","english":"psyllium","amount":"столовая ложка","group":"other"},
		{"name":"креатин","english":"creatine","amount":"5г","group":"other"}]}`,
	"кекс как крупа": `{"items":[
		{"name":"батончик 7 Days","english":"cake bar","amount":"","brand":"7Days","brand_said":"7 days","group":"sweets"},
		{"name":"пп пирог-кекс с орехами","english":"nut loaf","amount":"1","group":"refined_grains"},
		{"name":"капучино","english":"cappuccino","amount":"0.3","group":"drinks"},
		{"name":"круассан миндальный","english":"almond croissant","amount":"","group":"refined_grains"},
		{"name":"Dr Pepper","english":"Dr Pepper","amount":"0.3","brand":"Dr Pepper","brand_said":"др Пеппер","group":"drinks"},
		{"name":"чипсы Doritos","english":"tortilla chips","amount":"20г","brand":"Doritos","brand_said":"Доритос","group":"other"},
		{"name":"протеин","english":"protein powder","amount":"40г","group":"other"},
		{"name":"клетчатка","english":"fiber","amount":"столовая ложка","addition":true,"group":"other"},
		{"name":"креатин","english":"creatine","amount":"5г","addition":true,"group":"other"}]}`,
}

func TestPavelsDayCountsTheSameHoweverTheModelReadsIt(t *testing.T) {
	least, most := math.Inf(1), 0.0
	for name, args := range modelReadings {
		items := weighed(t, modelRead(t, listedDay, args))
		total := portion.Sum(items)
		least, most = min(least, total.Kcal), max(most, total.Kcal)
		cake := named(t, items, "кекс")
		powder := named(t, items, "протеин")
		creatine := named(t, items, "креатин")
		var lines []string
		for _, it := range items {
			lines = append(lines, fmt.Sprintf("%s %.0f г %.0f ккал (%s)", it.Name, it.Grams.Mid, it.Kcal(), it.Basis))
		}
		t.Logf("%s: %.0f ккал Б %.0f Ж %.0f У %.0f\n%s", name, total.Kcal, total.Protein, total.Fat, total.Carbs, strings.Join(lines, "\n"))
		if bar := named(t, items, "батончик"); math.Abs(bar.Grams.Mid-32) > 1 {
			t.Errorf("%s: one bar of 32 g weighs %.0f g (%s)", name, bar.Grams.Mid, bar.Basis)
		}
		if math.Abs(cake.Grams.Mid-140) > 1 {
			t.Errorf("%s: a piece of cake weighs %.0f g, the usual portion is 140 g", name, cake.Grams.Mid)
		}
		if protein := powder.Nutrients()[portion.Protein]; protein < 25 || powder.Kcal() < 130 {
			t.Errorf("%s: 40 g of protein powder gave %.0f kcal and %.0f g of protein", name, powder.Kcal(), protein)
		}
		if creatine.Kcal() > 0.5 || creatine.Nutrients()[portion.Carbs] > 0.05 {
			t.Errorf("%s: creatine has %.0f kcal and %.1f g of carbs", name, creatine.Kcal(), creatine.Nutrients()[portion.Carbs])
		}
	}
	if (most-least)/least > 0.05 {
		t.Errorf("the same message counted from %.0f to %.0f kcal", least, most)
	}
}

func TestAnAmountThatWasNotSaidDoesNotChangeTheWeight(t *testing.T) {
	for said, name := range map[string]string{
		"Пп пирог кекс с орехами": "пп пирог-кекс с орехами",
		"вчера ел пельмени":       "пельмени",
		"на обед конфеты":         "конфеты",
		"съел чипсы":              "чипсы",
		"немного орехов миндаль":  "миндаль",
	} {
		var weights []float64
		for _, amount := range []string{"", "1", "1 шт", "1 штука", "один", "1 порция", "1 пачка"} {
			raw, err := json.Marshal(map[string]any{"items": []map[string]any{{"name": name, "amount": amount, "group": "other"}}})
			if err != nil {
				t.Fatal(err)
			}
			weights = append(weights, weighed(t, modelRead(t, said, string(raw)))[0].Grams.Mid)
		}
		for _, g := range weights[1:] {
			if math.Abs(g-weights[0]) > 0.01 {
				t.Errorf("%q: the weight depends on an amount nobody said: %v", said, weights)
				break
			}
		}
	}
}

func TestTheDigitsOfABrandNameAreNotAQuantity(t *testing.T) {
	for said, tc := range map[string]struct {
		name, brandName, written string
		grams                    float64
	}{
		"7 days батончик":          {"батончик 7 Days", "7Days", "7 days", 32},
		"батончик 7days":           {"батончик", "7Days", "7days", 32},
		"2 батончика 7 days":       {"батончик 7 Days", "7Days", "7 days", 64},
		"7 штук батончиков 7 days": {"батончик 7 Days", "7Days", "7 days", 224},
	} {
		raw, err := json.Marshal(map[string]any{"items": []map[string]any{{"name": tc.name, "brand": tc.brandName, "brand_said": tc.written, "amount": "", "group": "sweets"}}})
		if err != nil {
			t.Fatal(err)
		}
		items := modelRead(t, said, string(raw))
		if got := weighed(t, items)[0].Grams.Mid; math.Abs(got-tc.grams) > 1 {
			t.Errorf("%q: %.0f g, want %.0f (amount %q)", said, got, tc.grams, items[0].Amount)
		}
	}
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: "вчера 7 days батончик", Asked: "вчера 7 days батончик"}.addMeal(tool)
	if _, err := logMeal(t, tool, `{"items":[{"name":"батончик 7 Days","amount":""}]}`); err != nil {
		t.Fatal(err)
	}
	if amount := forms.meals()[0].Items[0].Amount; strings.Contains(amount, "7") {
		t.Errorf("the name became an amount %q", amount)
	}
}

func TestASaidCountStillCounts(t *testing.T) {
	for said, want := range map[string]float64{
		"съел 1 конфету":    10,
		"съел одну конфету": 10,
		"съел 3 конфеты":    30,
		"две конфеты":       20,
		"один кусок торта":  125,
	} {
		name, group := "конфета", "sweets"
		if strings.Contains(said, "торт") {
			name = "кусок торта"
		}
		amount := "1"
		if strings.Contains(said, "3") {
			amount = "3"
		}
		if strings.Contains(said, "две") {
			amount = "две"
		}
		raw, err := json.Marshal(map[string]any{"items": []map[string]any{{"name": name, "amount": amount, "group": group}}})
		if err != nil {
			t.Fatal(err)
		}
		if got := weighed(t, modelRead(t, said, string(raw)))[0].Grams.Mid; math.Abs(got-want) > 1 {
			t.Errorf("%q: %.0f g, want %.0f", said, got, want)
		}
	}
}

type recordedDay struct {
	mu      sync.Mutex
	items   []map[string]any
	revised []models.MealRevise
}

const recordedID = "e026a002-7955-5b40-9036-a9c8b659475b"

func recordedItem(name string, grams, kcal float64, basis string) map[string]any {
	return map[string]any{"name": name, "grams": grams, "basis": basis, "nutrients": map[string]float64{"kcal": kcal}}
}

func (d *recordedDay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	record := map[string]any{"id": recordedID, "kind": "meal", "date": "2026-12-21", "data": map[string]any{"title": "Еда за 21.12", "items": d.items}}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/records/meal/"+recordedID:
		_ = json.NewEncoder(w).Encode(record)
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/records/meal":
		_ = json.NewEncoder(w).Encode([]any{record})
	case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/estimates/7/open":
		_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": models.OpenEstimate{Record: recordedID, Number: recordedID[:8]}})
	case r.Method == http.MethodPost && r.URL.Path == "/internal/v1/meals/7/revise":
		var in models.MealRevise
		_ = json.NewDecoder(r.Body).Decode(&in)
		d.revised = append(d.revised, in)
		out := models.MealRevision{Record: recordedID, Number: recordedID[:8], Answer: "1100 ккал · Б 50 · Ж 40 · У 130", Card: "card"}
		for _, item := range d.items {
			name, grams := item["name"].(string), item["grams"].(float64)
			kcal := item["nutrients"].(map[string]float64)["kcal"]
			for _, change := range in.Items {
				if change.Name == name && change.Grams > 0 {
					grams, kcal = change.Grams, kcal*change.Grams/grams
				}
			}
			out.Rows = append(out.Rows, models.MealRow{Name: name, Grams: math.Round(grams), Kcal: math.Round(kcal)})
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

func newRecordedDay(t *testing.T, said string) (*Static, *recordedDay) {
	t.Helper()
	return newSpokenDay(t, said, said)
}

func newSpokenDay(t *testing.T, said, asked string) (*Static, *recordedDay) {
	t.Helper()
	day := &recordedDay{items: []map[string]any{
		recordedItem("батончик 7 Days", 32, 139, "1 уп. по 32 г; состав от производителя: https://shop.example/7days"),
		recordedItem("пп пирог-кекс с орехами", 29, 95, "1 шт по 28 г; состав из базы блюд: кекс"),
		recordedItem("круассан миндальный", 56, 228, "1 шт по 57 г; состав из базы блюд: круассан"),
		recordedItem("котлета", 160, 300, "2 шт по 80 г; состав из базы блюд: котлета"),
	}}
	srv := httptest.NewServer(day)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{
		Core: coreclient.New(srv.URL), Tasks: srv.URL, ChatID: 7, Desk: &Desk{}, Said: said, Asked: asked,
		Now: func() time.Time { return time.Date(2026, 12, 22, 19, 31, 0, 0, time.UTC) },
	}.addMeal(tool)
	return tool, day
}

func revise(t *testing.T, tool *Static, args string) (string, error) {
	t.Helper()
	out, found, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(args))
	if !found {
		t.Fatal("revise_meal is not registered")
	}
	return out, err
}

func TestAComparisonIsCountedByCodeFromTheRecord(t *testing.T) {
	for said, tc := range map[string]struct {
		args  string
		grams float64
		how   string
	}{
		"Объем пп десерта как 4 батончика": {`{"items":[{"name":"пп пирог-кекс с орехами","like":{"name":"батончик","pieces":4,"volume":true}}]}`, 128, "4 × батончик 7 Days"},
		"пирог вдвое больше круассана":     {`{"items":[{"name":"пирог-кекс","like":{"name":"круассан","times":2}}]}`, 112, "круассан миндальный"},
		"пирог как половина той порции":    {`{"items":[{"name":"пирог-кекс","like":{"name":"пирог-кекс","times":0.5}}]}`, 14.5, "пирог-кекс"},
		"пирог размером как 3 котлеты":     {`{"items":[{"name":"пирог-кекс","like":{"name":"котлета","pieces":3}}]}`, 240, "3 × котлета по 80 г"},
		"пирог как два яблока":             {`{"items":[{"name":"пирог-кекс","like":{"name":"яблоко","pieces":2}}]}`, 400, "2 × яблоко"},
		"пирог на треть больше круассана":  {`{"items":[{"name":"пирог-кекс","like":{"name":"круассан","times":1.3333}}]}`, 74.7, "круассан миндальный"},
	} {
		tool, day := newRecordedDay(t, said)
		out, err := revise(t, tool, tc.args)
		if err != nil {
			t.Errorf("%q: %v", said, err)
			continue
		}
		if len(day.revised) != 1 || len(day.revised[0].Items) != 1 || math.Abs(day.revised[0].Items[0].Grams-tc.grams) > 0.6 || day.revised[0].Items[0].Verdict != "" {
			t.Errorf("%q: core was asked %+v, want %.1f g", said, day.revised, tc.grams)
			continue
		}
		if day.revised[0].Meal != recordedID[:8] {
			t.Errorf("%q: the record the grams were counted from is not the record revised: %q", said, day.revised[0].Meal)
		}
		var result map[string]any
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		answer, _ := result["answer"].(string)
		for _, want := range []string{"пп пирог-кекс с орехами: было 29 г, 95 ккал", fmt.Sprintf("стало %.0f г", math.Round(tc.grams)), tc.how} {
			if !strings.Contains(answer, want) {
				t.Errorf("%q: the answer %q lacks %q", said, answer, want)
			}
		}
		if !strings.HasPrefix(answer, "1100 ккал · Б 50") {
			t.Errorf("%q: the totals no longer open the answer: %q", said, answer)
		}
	}
}

func TestAComparisonThatCannotBeCountedIsAnHonestError(t *testing.T) {
	for said, tc := range map[string]struct{ args, want string }{
		"пирог как 4 батончика":      {`{"items":[{"name":"пирог-кекс","like":{"name":"батончик","pieces":5}}]}`, "5"},
		"пирог как 4 зюмзика":        {`{"items":[{"name":"пирог-кекс","like":{"name":"зюмзик","pieces":4}}]}`, "зюмзик"},
		"торт как 4 батончика":       {`{"items":[{"name":"торт","like":{"name":"батончик","pieces":4}}]}`, "торт"},
		"Объем десерта как батончик": {`{"items":[{"name":"пирог-кекс","grams":32}]}`, "like"},
		"пирог как 4":                {`{"items":[{"name":"пирог-кекс","like":{"name":"батончик"}}]}`, "pieces"},
	} {
		tool, day := newRecordedDay(t, said)
		if _, err := revise(t, tool, tc.args); err == nil || !strings.Contains(err.Error(), tc.want) || len(day.revised) != 0 {
			t.Errorf("%q: error %v, revised %+v", said, err, day.revised)
		}
	}
}

func TestEveryRevisionSaysWhatItChanged(t *testing.T) {
	tool, _ := newRecordedDay(t, "пирога было 100 г")
	out, err := revise(t, tool, `{"items":[{"name":"пп пирог-кекс с орехами","grams":100}]}`)
	if err != nil || !strings.Contains(out, "было 29 г, 95 ккал → стало 100 г") {
		t.Errorf("%s %v", out, err)
	}
	tool, _ = newRecordedDay(t, "пирога было больше")
	out, err = revise(t, tool, `{"items":[{"name":"пп пирог-кекс с орехами","verdict":"higher"}]}`)
	if err != nil || !strings.Contains(out, "не изменились") {
		t.Errorf("a step that moved nothing must be said: %s %v", out, err)
	}
	tool, _ = newRecordedDay(t, "пирога было 29 г")
	out, err = revise(t, tool, `{"items":[{"name":"пирог-кекс","amount":"29 г"}]}`)
	if err != nil || !strings.Contains(out, "по его словам «29 г» выходит столько же, строка уже верна") {
		t.Errorf("a row that already follows his words must be called right: %s %v", out, err)
	}
}

func TestARevisionTakesOnlyTheWordsHeSaidAboutThatFood(t *testing.T) {
	const told = "Пп пирог кекс с орехами\n\nНебольшая котлета\n\nКруасан миндальный"
	for name, tc := range map[string]struct{ asked, args, amount, refused string }{
		"a size said about another food":   {"Нереалистичный бред", `{"items":[{"name":"пп пирог-кекс с орехами","amount":"небольшой кусок"}]}`, "", "небольшой"},
		"a size said about this food":      {"Нереалистичный бред", `{"items":[{"name":"котлета","amount":"небольшая"}]}`, "небольшая", ""},
		"a size said just now":             {"пирог был маленький", `{"items":[{"name":"пп пирог-кекс с орехами","amount":"маленький"}]}`, "маленький", ""},
		"a figure he never said":           {"пирог был маленький", `{"items":[{"name":"пп пирог-кекс с орехами","amount":"50 г"}]}`, "", "50"},
		"a size in a message with no name": {"нет, он был маленький", `{"items":[{"name":"пп пирог-кекс с орехами","amount":"маленький"}]}`, "маленький", ""},
	} {
		tool, day := newSpokenDay(t, told+"\n"+tc.asked, tc.asked)
		_, err := revise(t, tool, tc.args)
		if tc.refused != "" {
			if err == nil || !strings.Contains(err.Error(), tc.refused) || len(day.revised) != 0 {
				t.Errorf("%s: error %v, revised %+v", name, err, day.revised)
			}
			continue
		}
		if err != nil || len(day.revised) != 1 || day.revised[0].Items[0].Amount != tc.amount {
			t.Errorf("%s: error %v, revised %+v", name, err, day.revised)
		}
	}
}

func TestAnUnfoundBrandStillKeepsTheVolumeHeSaid(t *testing.T) {
	for _, name := range []string{"Dr Pepper", "Др Пеппер", "газировка Dr Pepper"} {
		forms := &openedForms{}
		srv := httptest.NewServer(forms)
		t.Cleanup(srv.Close)
		tool := NewStatic()
		FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: listedDay, Asked: listedDay, Brands: brandsByName{}}.addMeal(tool)
		args := `{"title":"Еда","items":[{"name":"` + name + `","english":"Dr Pepper","amount":"0.3","brand":"Dr Pepper","brand_said":"др Пеппер","generic":"кола","group":"drinks"}]}`
		if _, err := logMeal(t, tool, args); err != nil {
			t.Fatal(err)
		}
		it := forms.meals()[0].Items[0]
		t.Logf("%s: %+v", name, it)
		tables, err := portion.DefaultTables()
		if err != nil {
			t.Fatal(err)
		}
		if read := tables.ParseAmount(it.Amount); read.Count != 0.3 && read.ML != 300 {
			t.Errorf("%s: the volume is lost, amount %q reads as %+v", name, it.Amount, read)
		}
	}
}
