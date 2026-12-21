package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
)

func TestAGroupWithoutSetsWasSkippedOnlyWhenItIsSaid(t *testing.T) {
	for raw, skipped := range map[string]bool{
		`{"name":"Икры"}`:                                       false,
		`{"name":"Икры","sets":4}`:                              false,
		`{"name":"Икры","sets":0}`:                              true,
		`{"name":"Икры","skipped":true}`:                        true,
		`{"name":"Икры","sets":0,"exercises":[{"name":"Жим"}]}`: false,
	} {
		var g groupArgs
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			t.Fatal(err)
		}
		if got := g.done(); got.Skipped != skipped {
			t.Errorf("%s: skipped %v", raw, got.Skipped)
		}
	}
}

type openedForms struct {
	mu   sync.Mutex
	list []models.FormOpening
}

func (o *openedForms) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var in models.FormOpening
	_ = json.NewDecoder(r.Body).Decode(&in)
	o.mu.Lock()
	o.list = append(o.list, in)
	o.mu.Unlock()
	_ = json.NewEncoder(w).Encode(models.FormCard{ID: uuid.New(), Kind: in.Kind, Text: "card", Answer: "600 ккал"})
}

func (o *openedForms) meals() []models.MealReport {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []models.MealReport
	for _, f := range o.list {
		if f.Meal != nil {
			out = append(out, *f.Meal)
		}
	}
	return out
}

func photoBlock() foodphoto.Block {
	return foodphoto.Block{Number: 1, Photos: []int{1}, Items: []models.MealItem{
		{Name: "куриная грудка жареная", Group: "poultry", State: "fried", Flags: []string{"на масле"}, Guess: 150, GuessLow: 95, GuessHigh: 235, Per100: map[string]float64{"kcal": 190, "protein": 28, "fat": 8, "carbs": 0}},
		{Name: "рис отварной", Group: "refined_grains", State: "boiled", Guess: 180, GuessLow: 115, GuessHigh: 280, Food: "Рис варёный", Per100: map[string]float64{"kcal": 130, "protein": 2.7, "fat": 0.3, "carbs": 28, "fiber": 0.4}},
	}}
}

func mealTool(t *testing.T, withBlock bool) (*Static, *openedForms) {
	t.Helper()
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	run := uuid.New()
	shelf := &foodphoto.Shelf{}
	if withBlock {
		shelf.Put(run.String(), []foodphoto.Block{photoBlock()})
	}
	scope := FormScope{Core: coreclient.New(srv.URL), ChatID: 7, RunID: &run, Desk: &Desk{}, Shelf: shelf, Photos: []string{"att1"}}
	tool := NewStatic()
	scope.addMeal(tool)
	return tool, forms
}

func logMeal(t *testing.T, tool *Static, args string) (string, error) {
	t.Helper()
	out, found, err := tool.Execute(context.Background(), "log_meal", json.RawMessage(args))
	if !found {
		t.Fatal("log_meal is not registered")
	}
	return out, err
}

func TestAPhotoBlockReachesCoreUnchanged(t *testing.T) {
	tool, forms := mealTool(t, true)
	out, err := logMeal(t, tool, `{"photo":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "600 ккал") {
		t.Errorf("answer %s", out)
	}
	meals := forms.meals()
	if len(meals) != 1 || !reflect.DeepEqual(meals[0].Items, photoBlock().Items) || meals[0].Photo != "att1" {
		t.Fatalf("meals %+v", meals)
	}
}

func TestTheItemsTheModelRewroteDoNotReplaceTheBlock(t *testing.T) {
	tool, forms := mealTool(t, true)
	args := `{"photo":1,"items":[{"name":"куриная грудка жареная","amount":"","kcal":1,"protein":1,"fat":1,"carbs":1,"guess":999},{"name":"рис отварной","amount":"","kcal":1,"protein":1,"fat":1,"carbs":1}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	if meals := forms.meals(); len(meals) != 1 || !reflect.DeepEqual(meals[0].Items, photoBlock().Items) {
		t.Fatalf("meals %+v", meals)
	}
}

func TestAProductAddedByTheModelIsAppendedToTheBlock(t *testing.T) {
	tool, forms := mealTool(t, true)
	args := `{"photo":1,"items":[{"name":"сок апельсиновый","english":"orange juice","amount":"200мл","group":"drinks","kcal":45,"protein":0.7,"fat":0.2,"carbs":10,"fiber":0.2}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	meals := forms.meals()
	if len(meals) != 1 || len(meals[0].Items) != 3 {
		t.Fatalf("meals %+v", meals)
	}
	if !reflect.DeepEqual(meals[0].Items[:2], photoBlock().Items) {
		t.Errorf("the block items changed: %+v", meals[0].Items[:2])
	}
	if juice := meals[0].Items[2]; juice.Name != "сок апельсиновый" || juice.Amount != "200мл" || len(juice.Per100) != 0 || juice.Guess != 0 || juice.Grams != 0 {
		t.Errorf("juice %+v", juice)
	}
}

func TestAWeightFromTheCaptionChangesOnlyThatItem(t *testing.T) {
	tool, forms := mealTool(t, true)
	args := `{"photo":1,"items":[{"name":"рис отварной","amount":"250 г"}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	meals := forms.meals()
	if len(meals) != 1 || len(meals[0].Items) != 2 {
		t.Fatalf("meals %+v", meals)
	}
	rice := meals[0].Items[1]
	if rice.Amount != "250 г" || rice.Guess != 0 || rice.GuessLow != 0 || rice.GuessHigh != 0 || rice.Food != "Рис варёный" {
		t.Errorf("rice %+v", rice)
	}
	if !reflect.DeepEqual(meals[0].Items[0], photoBlock().Items[0]) {
		t.Errorf("the chicken changed: %+v", meals[0].Items[0])
	}
}

func TestAnUnknownBlockNumberIsAToolError(t *testing.T) {
	tool, forms := mealTool(t, true)
	_, err := logMeal(t, tool, `{"photo":2}`)
	if err == nil || !strings.Contains(err.Error(), "блока фото 2 нет") || !strings.Contains(err.Error(), "есть блоки: 1") {
		t.Fatalf("error %v", err)
	}
	if len(forms.meals()) != 0 {
		t.Error("a form was opened for a block that does not exist")
	}
}

func TestABlockOfAnotherRunIsNotVisible(t *testing.T) {
	tool, forms := mealTool(t, false)
	_, err := logMeal(t, tool, `{"photo":1}`)
	if err == nil || !strings.Contains(err.Error(), "не разбиралось") || len(forms.meals()) != 0 {
		t.Fatalf("error %v, %d forms", err, len(forms.meals()))
	}
}

func TestWithoutAPhotoTheItemsAreTakenAsTheyAre(t *testing.T) {
	tool, forms := mealTool(t, true)
	args := `{"items":[{"name":"гречка варёная","amount":"200","kcal":110,"protein":4,"fat":1,"carbs":21}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	meals := forms.meals()
	if len(meals) != 1 || len(meals[0].Items) != 1 || meals[0].Items[0].Name != "гречка варёная" || meals[0].Items[0].Amount != "200" {
		t.Fatalf("meals %+v", meals)
	}
	if _, err := logMeal(t, tool, `{}`); err == nil || !strings.Contains(err.Error(), "items или photo") {
		t.Errorf("error %v", err)
	}
}

func TestAPhotoBlockNeedsARun(t *testing.T) {
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	scope := FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Shelf: &foodphoto.Shelf{}}
	tool := NewStatic()
	scope.addMeal(tool)
	if _, err := logMeal(t, tool, `{"photo":1}`); err == nil || len(forms.meals()) != 0 {
		t.Errorf("error %v", err)
	}
}

func TestTheToolSchemaOffersTheBlockNumber(t *testing.T) {
	tool, _ := mealTool(t, false)
	for _, def := range tool.Definitions(context.Background()) {
		if def.Function.Name != "log_meal" {
			continue
		}
		props, _ := def.Function.Parameters["properties"].(map[string]any)
		if _, ok := props["photo"]; !ok {
			t.Error("log_meal has no photo property")
		}
		if required, _ := def.Function.Parameters["required"].([]string); len(required) != 0 {
			t.Errorf("required %v", required)
		}
		return
	}
	t.Fatal("log_meal is not defined")
}

type brandShelf struct {
	asked []brand.Query
	found map[string]brand.Found
}

func (b *brandShelf) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	for i, q := range queries {
		b.asked = append(b.asked, q)
		out[i] = b.found[q.Brand]
	}
	return out
}

func scopeWith(t *testing.T, said string, brands Brands) (*Static, *openedForms) {
	t.Helper()
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Shelf: &foodphoto.Shelf{}, Said: said, Brands: brands}.addMeal(tool)
	return tool, forms
}

func TestNumbersTheUserDidNotSayAreRefused(t *testing.T) {
	tool, forms := scopeWith(t, "съел 2 яблока и пол-литра кефира 0,5", nil)
	if _, err := logMeal(t, tool, `{"items":[{"name":"яблоко","amount":"300 г"}]}`); err == nil || !strings.Contains(err.Error(), "300") || len(forms.meals()) != 0 {
		t.Fatalf("an invented weight was taken: %v", err)
	}
	if _, err := logMeal(t, tool, `{"items":[{"name":"яблоко","amount":"2"},{"name":"кефир","amount":"0.5"}]}`); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyANamedBrandIsLookedUp(t *testing.T) {
	shelf := &brandShelf{found: map[string]brand.Found{"Krokko": {OK: true, Food: models.BrandFood{Title: "Krokko cheese", Kcal: 480, Protein: 6, Fat: 24, Carbs: 60, PackGrams: 90, Source: "https://krokko.example"}}}}
	tool, forms := scopeWith(t, "полпачки крокко сырных и куриная ножка", shelf)
	args := `{"items":[{"name":"чипсы сырные","amount":"полпачки","brand":"Krokko","brand_said":"крокко","group":"other"},{"name":"куриная ножка запечённая","amount":"","group":"poultry","piece_g":120}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	if len(shelf.asked) != 1 || shelf.asked[0].Said != "крокко" || shelf.asked[0].Message == "" {
		t.Fatalf("looked up %+v", shelf.asked)
	}
	items := forms.meals()[0].Items
	if items[1].PieceG != 120 {
		t.Errorf("the guess of one piece was lost: %+v", items[1])
	}
	if items[0].Per100["kcal"] != 480 || items[0].Label.Pack != 90 || items[0].Label.Source == "" || items[0].Name != "крокко чипсы сырные" {
		t.Errorf("chips %+v", items[0])
	}
	if len(items[1].Per100) != 0 || items[1].Label.Source != "" {
		t.Errorf("leg %+v", items[1])
	}
}

func TestWordsOutsideTheBaseAreAskedAboutOnce(t *testing.T) {
	tool, forms := scopeWith(t, "гурмелло шоколадное и ватрушка с творогом", &brandShelf{})
	args := `{"items":[{"name":"гурмелло шоколадное","amount":"","group":"sweets"},{"name":"ватрушка с творогом","amount":"","group":"sweets"}]}`
	_, err := logMeal(t, tool, args)
	if err == nil || !strings.Contains(err.Error(), "гурмелло") || strings.Contains(err.Error(), "ватрушка") || len(forms.meals()) != 0 {
		t.Fatalf("error %v, %d forms", err, len(forms.meals()))
	}
	if _, err := logMeal(t, tool, args); err != nil || len(forms.meals()) != 1 {
		t.Errorf("the second call: %v, %d forms", err, len(forms.meals()))
	}
}

func TestTheDayGoesToCoreWithoutATime(t *testing.T) {
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	now := time.Date(2026, 3, 5, 21, 0, 0, 0, time.UTC)
	scope := FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Now: func() time.Time { return now }}
	tool := NewStatic()
	scope.addMeal(tool)
	if _, err := logMeal(t, tool, `{"date":"2026-03-02","kind":"day","items":[{"name":"плов","amount":""}]}`); err != nil {
		t.Fatal(err)
	}
	if _, err := logMeal(t, tool, `{"date":"вчера","time":"13:30","items":[{"name":"борщ","amount":""}]}`); err != nil {
		t.Fatal(err)
	}
	meals := forms.meals()
	if len(meals) != 2 || meals[0].Date != "2026-03-02" || meals[0].At != nil || !meals[0].WholeDay || meals[0].Kind != "" {
		t.Fatalf("meals %+v", meals)
	}
	if want := time.Date(2026, 3, 4, 13, 30, 0, 0, time.UTC); meals[1].At == nil || !meals[1].At.Equal(want) || meals[1].WholeDay {
		t.Errorf("the lunch of yesterday %+v", meals[1])
	}
}

func TestARevisionTakesOnlyTheNumbersThatWereSaid(t *testing.T) {
	tool, _ := scopeWith(t, "риса было 180 грамм", nil)
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"рис","grams":90}]}`)); err == nil || !strings.Contains(err.Error(), "90") {
		t.Errorf("an invented weight was taken: %v", err)
	}
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"рис","grams":180}]}`)); err != nil && strings.Contains(err.Error(), "нет числа") {
		t.Errorf("a said weight was refused: %v", err)
	}
}

func TestTheMessageCompletesWhatTheModelLeftOut(t *testing.T) {
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	asked := "плов пп\nнемного салата из капусты"
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: asked, Asked: asked}.addMeal(tool)
	if _, err := logMeal(t, tool, `{"items":[{"name":"плов","amount":""},{"name":"салат из капусты","amount":""}]}`); err != nil {
		t.Fatal(err)
	}
	items := forms.meals()[0].Items
	if !reflect.DeepEqual(items[0].Flags, []string{"пп"}) || !strings.Contains(items[1].Amount, "немного") {
		t.Errorf("items %+v", items)
	}
}

func TestTheWorkoutQuestionNamesTheDayOfTheForm(t *testing.T) {
	now := time.Date(2026, 12, 21, 20, 25, 0, 0, time.FixedZone("Asia/Qyzylorda", 5*3600))
	for date, want := range map[string]string{"вчера": "за 20.12 (вс)", "сегодня": "за 21.12 (пн)", "": "за 21.12 (пн)"} {
		if got := workoutQuestion(date, now); !strings.Contains(got, want) {
			t.Errorf("%q: %q has no %q", date, got, want)
		}
	}
}

func TestTheChoiceQuestionSaysHowManyMayBePicked(t *testing.T) {
	several := choiceQuestion(models.ChoiceRequest{Question: "Чем займёшься?", Options: []string{"Кино", "Книга"}, Multiple: true})
	one := choiceQuestion(models.ChoiceRequest{Question: "Чем займёшься?", Options: []string{"Кино", "Книга"}})
	if !strings.Contains(several, "несколько") || strings.Contains(one, "несколько") || !strings.Contains(one, "Кино; Книга") {
		t.Errorf("%q / %q", several, one)
	}
}
