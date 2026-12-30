package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const keptRecord = "2b3c4d5e-0000-4000-8000-000000000000"

type kitchen struct {
	open    *models.OpenEstimate
	beside  []models.DayMeal
	known   map[string]models.KnownDish
	reports []models.MealReport
	deleted bool
}

func lineOf(it models.MealItem) models.MealLine {
	out := models.MealLine{Name: it.Name, Brand: it.Brand, Said: it.Amount, Label: it.Label, Item: &it}
	if a := it.Appraisal; a != nil {
		k := a.Grams / 100
		out.Grams, out.Kcal, out.Protein, out.Fat, out.Carbs = a.Grams, a.Kcal*k, a.Protein*k, a.Fat*k, a.Carbs*k
		out.Low, out.High, out.Weighed, out.Basis = a.Low, a.High, a.Weighed, a.Why
	}
	return out
}

func linesOf(items []models.MealItem) []models.MealLine {
	out := make([]models.MealLine, len(items))
	for i, it := range items {
		out[i] = lineOf(it)
	}
	return out
}

func (k *kitchen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	var in models.FormOpening
	if r.Method == http.MethodPost && !strings.HasSuffix(r.URL.Path, "/revise") {
		_ = json.NewDecoder(r.Body).Decode(&in)
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/draft"):
		lines := linesOf(in.Meal.Items)
		for i := range lines {
			if known, ok := k.known[lines[i].Name]; ok {
				lines[i].Known = &known
			}
		}
		reply(models.MealDraft{Date: "2026-12-14", Lines: lines, Beside: k.beside})
	case strings.HasSuffix(r.URL.Path, "/open"):
		reply(map[string]any{"found": k.open != nil, "estimate": k.open})
	case strings.HasSuffix(r.URL.Path, "/revise"):
		k.deleted = true
		reply(models.MealRevision{Record: keptRecord, Number: keptRecord[:8], Deleted: true, Beside: k.beside})
	default:
		if in.Meal != nil {
			k.reports = append(k.reports, *in.Meal)
			k.open = &models.OpenEstimate{Record: keptRecord, Number: keptRecord[:8], Date: "2026-12-14", Title: in.Meal.Title, Lines: linesOf(in.Meal.Items), Beside: k.beside}
		}
		reply(models.FormCard{ID: uuid.New(), Kind: in.Kind, Text: "карточка", Record: keptRecord})
	}
}

func (k *kitchen) last() models.MealReport { return k.reports[len(k.reports)-1] }

type nutritionist struct {
	sheets []appraise.Sheet
	give   func(row appraise.Row) appraise.Portion
	away   bool
}

func (n *nutritionist) appraise(_ context.Context, sheet appraise.Sheet) ([]appraise.Portion, error) {
	n.sheets = append(n.sheets, sheet)
	if n.away {
		return nil, errors.New("модель не ответила")
	}
	out := make([]appraise.Portion, len(sheet.Rows))
	for i, row := range sheet.Rows {
		out[i] = appraise.Portion{Appraisal: models.Appraisal{Grams: 100, Low: 80, High: 130, Kcal: 200, Protein: 10, Fat: 8, Carbs: 20, Why: "обычная порция"}}
		if n.give != nil {
			out[i] = n.give(row)
		}
	}
	return out, nil
}

type shelf map[string]models.BrandFood

func (s shelf) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	for i, q := range queries {
		food, ok := s[q.Brand]
		out[i] = brand.Found{Food: food, OK: ok}
	}
	return out
}

func mealDesk(t *testing.T, k *kitchen, n *nutritionist, change func(*Scope)) *Static {
	t.Helper()
	srv := httptest.NewServer(k)
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.FixedZone("UTC+5", 5*3600))
	s := Scope{Core: coreclient.New(srv.URL), ChatID: 7, Now: func() time.Time { return now }, Told: now, Today: "2026-12-14", Appraise: n.appraise}
	if change != nil {
		change(&s)
	}
	return NewMealTools(s)
}

func do(t *testing.T, tool *Static, name, args string) (string, error) {
	t.Helper()
	out, known, err := tool.Execute(context.Background(), name, json.RawMessage(args))
	if !known {
		t.Fatalf("%s is not registered", name)
	}
	return out, err
}

func TestKnownNumbersAreKeptAndTheRestIsAppraised(t *testing.T) {
	k, n := &kitchen{beside: recordedBefore()}, &nutritionist{}
	tool := mealDesk(t, k, n, func(s *Scope) {
		s.Asked, s.Earlier = "обед: кекс 63 г и плов с курицей", "вчера был суп"
	})
	out, err := do(t, tool, "log_meal", `{"title":"Обед","items":[
		{"name":"кекс","amount":"63 г","grams":63,"per_100":{"kcal":400,"protein":6,"fat":20,"carbs":49},"from":"этикетка на фото"},
		{"name":"плов с курицей","amount":"тарелка"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || len(n.sheets[0].Rows) != 1 || n.sheets[0].Rows[0].Name != "плов с курицей" || n.sheets[0].Said != "обед: кекс 63 г и плов с курицей" || n.sheets[0].Earlier != "вчера был суп" {
		t.Fatalf("only the unknown row goes to the appraiser: %+v", n.sheets)
	}
	items := k.last().Items
	if cake := items[0].Appraisal; cake == nil || cake.Grams != 63 || cake.Kcal != 400 || !cake.Weighed || cake.Why != "этикетка на фото" {
		t.Errorf("the numbers of the label changed: %+v", items[0].Appraisal)
	}
	contains(t, out, "Записано: запись #2b3c4d5e", "1. кекс", "63 г, 252 ккал", "2. плов с курицей", "100 г, 200 ккал", "вес оценён, пределы 80–130 г", "Итого: 452 ккал", "Запись #3c51ab20", "Весь день, все записи вместе: 832 ккал")
}

func TestABrandIsLookedUpAndGivenToTheAppraiser(t *testing.T) {
	k, n := &kitchen{}, &nutritionist{}
	tool := mealDesk(t, k, n, func(s *Scope) {
		s.Asked = "чипсы доритос 20 г, вафли незнакомка"
		s.Brands = shelf{"Doritos": {Title: "Doritos", Kcal: 505, Protein: 7, Fat: 25, Carbs: 62, PackGrams: 100, Source: "https://shop.example/doritos"}}
	})
	out, err := do(t, tool, "log_meal", `{"items":[{"name":"чипсы","brand":"Doritos","amount":"20 г"},{"name":"вафли","brand":"Незнакомка"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	rows := n.sheets[0].Rows
	if len(rows) != 2 || len(rows[0].Facts) != 1 || !strings.Contains(rows[0].Facts[0], "505 ккал") || rows[0].Web || !rows[1].Web || len(rows[1].Facts) != 0 {
		t.Errorf("rows %+v", rows)
	}
	contains(t, out, "Страница «Незнакомка вафли» в интернете не нашлась")
}

func TestTheSameFoodIsNotRecordedTwiceByMistake(t *testing.T) {
	k := &kitchen{beside: recordedBefore()}
	tool := mealDesk(t, k, &nutritionist{}, nil)
	const again = `"items":[{"name":"овсянка"},{"name":"куриный суп"}]}`
	if _, err := do(t, tool, "log_meal", `{`+again); err == nil || !strings.Contains(err.Error(), "уже записана") || !strings.Contains(err.Error(), "meal=3c51ab20") || len(k.reports) != 0 {
		t.Fatalf("%v, saved %d", err, len(k.reports))
	}
	if _, err := do(t, tool, "log_meal", `{"again":true,`+again); err != nil || len(k.reports) != 1 {
		t.Errorf("one more portion: %v, saved %d", err, len(k.reports))
	}
}

func TestNothingIsRecordedWithoutAnAppraisal(t *testing.T) {
	k := &kitchen{}
	tool := mealDesk(t, k, &nutritionist{away: true}, nil)
	if _, err := do(t, tool, "log_meal", `{"items":[{"name":"плов"}]}`); err == nil || !strings.Contains(err.Error(), "не записано") || len(k.reports) != 0 {
		t.Errorf("%v, saved %d", err, len(k.reports))
	}
}

func TestImpossibleNumbersAreRefused(t *testing.T) {
	tool := mealDesk(t, &kitchen{}, &nutritionist{}, nil)
	for name, args := range map[string]string{
		"more than pure fat": `{"items":[{"name":"кекс","grams":63,"per_100":{"kcal":1400,"protein":6,"fat":20,"carbs":49}}]}`,
		"negative":           `{"items":[{"name":"кекс","grams":-5}]}`,
		"no name":            `{"items":[{"grams":5}]}`,
		"nothing":            `{"items":[]}`,
	} {
		if _, err := do(t, tool, "log_meal", args); err == nil {
			t.Errorf("%s was recorded", name)
		}
	}
}

func dinner() *kitchen {
	k := &kitchen{}
	k.open = &models.OpenEstimate{Record: keptRecord, Number: keptRecord[:8], Date: "2026-12-14", Title: "Ужин", Lines: linesOf([]models.MealItem{
		{Name: "штрудель", Amount: "кусок", Appraisal: &models.Appraisal{Grams: 150, Low: 120, High: 180, Kcal: 250, Protein: 4, Fat: 12, Carbs: 32, Why: "кусок кофейни"}},
		{Name: "булочка", Appraisal: &models.Appraisal{Grams: 60, Kcal: 300, Protein: 8, Fat: 8, Carbs: 50, Weighed: true, Why: "сказал сам"}},
	})}
	return k
}

func TestAnEditTouchesOnlyTheNamedRow(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	desk := mealDesk(t, k, n, func(s *Scope) { s.Asked = "там 100 грамм" })
	out, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"grams":100,"from":"сказал сам"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 0 {
		t.Errorf("a weight he named needs no appraiser: %+v", n.sheets)
	}
	items := k.last().Items
	if items[0].Appraisal.Grams != 100 || items[0].Appraisal.Kcal != 250 || !items[0].Appraisal.Weighed || items[1].Appraisal.Grams != 60 || k.last().Record != keptRecord {
		t.Errorf("items %+v %+v", items[0].Appraisal, items[1].Appraisal)
	}
	contains(t, out, "Исправлено", "Было 555 ккал, стало 430 ккал", "штрудель: было 150 г и 375 ккал, стало 100 г и 250 ккал")
	if strings.Contains(out, "булочка: было") {
		t.Errorf("the other row is told as changed:\n%s", out)
	}
}

func TestAWeightHeDidNotNameStaysAnEstimate(t *testing.T) {
	k := &kitchen{}
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Asked = "творог, 45 белка" })
	if _, err := do(t, desk, "log_meal", `{"items":[{"name":"творог","grams":409,"per_100":{"kcal":100,"protein":11,"fat":4,"carbs":4},"from":"посчитано"}]}`); err != nil {
		t.Fatal(err)
	}
	if curd := k.last().Items[0].Appraisal; curd.Weighed || curd.Grams != 409 || curd.Low >= 409 || curd.High <= 409 {
		t.Errorf("a counted weight is told as his own: %+v", curd)
	}
}

func TestCaloriesHeNamesChangeTheRecipeAndNotTheWeight(t *testing.T) {
	k := dinner()
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Asked = "штрудель 300 ккал" })
	if _, err := do(t, desk, "edit_meal", `{"changes":[{"row":1,"kcal":300,"from":"сказал сам"}]}`); err != nil {
		t.Fatal(err)
	}
	if strudel := k.last().Items[0].Appraisal; strudel.Grams != 150 || strudel.Kcal != 200 || strudel.Protein != 3.2 {
		t.Errorf("%+v", strudel)
	}
}

func TestANumberIsCheckedOnThePageItIsTakenFrom(t *testing.T) {
	k := &kitchen{}
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) {
		s.Page = func(context.Context, string) (string, string, error) {
			return "Компот", "Компот вишнёвый. Калорийность 40 ккал на 100 г", nil
		}
	})
	const compote = `{"items":[{"name":"компот","per_100":{"kcal":%s,"carbs":10},"grams":200,"from":"https://food.example/compote"}]}`
	if _, err := do(t, desk, "log_meal", strings.Replace(compote, "%s", "60", 1)); err == nil || !strings.Contains(err.Error(), "нет 60 ккал") || len(k.reports) != 0 {
		t.Errorf("%v, saved %d", err, len(k.reports))
	}
	if _, err := do(t, desk, "log_meal", strings.Replace(compote, "%s", "40", 1)); err != nil || len(k.reports) != 1 {
		t.Errorf("%v, saved %d", err, len(k.reports))
	}
}

func TestOrdinaryFoodIsAppraisedByTheReferenceAndNotSearched(t *testing.T) {
	n := &nutritionist{}
	if _, err := do(t, mealDesk(t, &kitchen{}, n, nil), "log_meal", `{"items":[{"name":"борщ в столовой","cafe":true},{"name":"компот","cafe":true}]}`); err != nil {
		t.Fatal(err)
	}
	rows := n.sheets[0].Rows
	if rows[0].Web || rows[1].Web || len(rows[0].Facts) != 1 || !strings.Contains(rows[0].Facts[0], "борщ") || len(rows[1].Facts) != 1 || !strings.Contains(rows[1].Facts[0], "55 ккал") {
		t.Errorf("rows %+v", rows)
	}
}

func TestLessOrMoreGoesToTheAppraiserWithWhatWas(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	if _, err := do(t, mealDesk(t, k, n, nil), "edit_meal", `{"changes":[{"row":1,"direction":"less"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || len(n.sheets[0].Rows) != 1 || n.sheets[0].Rows[0].Want != appraise.Lower || n.sheets[0].Rows[0].Was == nil || n.sheets[0].Rows[0].Was.Grams != 150 {
		t.Fatalf("sheets %+v", n.sheets)
	}
	if got := k.last().Items[1].Appraisal; got.Grams != 60 || got.Kcal != 300 {
		t.Errorf("the other row changed: %+v", got)
	}
}

func TestTheWholeRecordIsAppraisedAgainWhenHeDisputesIt(t *testing.T) {
	k, n := dinner(), &nutritionist{give: func(appraise.Row) appraise.Portion {
		return appraise.Portion{Appraisal: models.Appraisal{Grams: 200, Kcal: 300}}
	}}
	if _, err := do(t, mealDesk(t, k, n, nil), "edit_meal", `{"direction":"more"}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || n.sheets[0].Want != appraise.Higher || len(n.sheets[0].Rows) != 2 || n.sheets[0].Rows[1].Told.Grams != 60 {
		t.Errorf("sheets %+v", n.sheets)
	}
}

func TestATotalHeNamedKeepsTheWeightsHeNamed(t *testing.T) {
	k := dinner()
	tool := mealDesk(t, k, &nutritionist{}, nil)
	if _, err := do(t, tool, "edit_meal", `{"total_kcal":430}`); err != nil {
		t.Fatal(err)
	}
	items := k.last().Items
	if items[0].Appraisal.Grams != 100 || items[1].Appraisal.Grams != 60 {
		t.Errorf("items %+v %+v", items[0].Appraisal, items[1].Appraisal)
	}
	if _, err := do(t, tool, "edit_meal", `{"total_kcal":100}`); err == nil || !strings.Contains(err.Error(), "не сходится") {
		t.Errorf("an impossible total: %v", err)
	}
}

func TestRowsAreAddedRemovedAndNamed(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	tool := mealDesk(t, k, n, nil)
	out, err := do(t, tool, "edit_meal", `{"changes":[{"row":2,"remove":true}],"add":[{"name":"чай","grams":300,"per_100":{"kcal":1},"from":"сказал сам"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if items := k.last().Items; len(items) != 2 || items[0].Name != "штрудель" || items[1].Name != "чай" {
		t.Errorf("items %+v", items)
	}
	contains(t, out, "Новая строка: чай", "Убрано: булочка, 180 ккал")
	if _, err := do(t, tool, "edit_meal", `{"changes":[{"row":9,"remove":true}]}`); err == nil || !strings.Contains(err.Error(), "1. штрудель") {
		t.Errorf("a wrong row must be answered with the rows there are: %v", err)
	}
	if _, err := do(t, tool, "edit_meal", `{}`); err == nil {
		t.Error("an empty edit went through")
	}
}

func TestAMealWithEveryRowRemovedIsDeletedOnlyAfterItIsConfirmed(t *testing.T) {
	k := dinner()
	k.beside = recordedBefore()
	k.open.RecordedAt = time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)
	desk := mealDesk(t, k, &nutritionist{}, func(s *Scope) { s.Asked = "на выходных ужин не нужен" })
	const gone = `"changes":[{"row":1,"remove":true},{"row":2,"remove":true}]`
	_, held := do(t, desk, "edit_meal", `{`+gone+`}`)
	if held == nil || k.deleted || len(k.reports) != 0 {
		t.Fatalf("deleted at once: %v", held)
	}
	contains(t, held.Error(), "Пока ничего не удалено", "14:30", "«Ужин» исчезнет всё", "штрудель — 150 г, 375 ккал", "булочка — 60 г, 180 ккал", "Всего 555 ккал", "«на выходных ужин не нужен»")
	code := strings.Split(strings.Split(held.Error(), `confirm="`)[1], `"`)[0]
	if _, err := do(t, desk, "edit_meal", `{"confirm":"0000",`+gone+`}`); err == nil || k.deleted {
		t.Fatal("a wrong code deletes")
	}
	out, err := do(t, desk, "edit_meal", `{"confirm":"`+code+`",`+gone+`}`)
	if err != nil || !k.deleted || len(k.reports) != 0 {
		t.Fatalf("%v, deleted %v", err, k.deleted)
	}
	contains(t, out, "Удалена целиком запись #2b3c4d5e", "«Ужин», 555 ккал", "Весь день, все записи вместе: 380 ккал")
}

func TestAnotherFoodInARowIsAppraisedAnew(t *testing.T) {
	k, n := dinner(), &nutritionist{}
	if _, err := do(t, mealDesk(t, k, n, nil), "edit_meal", `{"changes":[{"row":2,"name":"круассан с миндалём"}]}`); err != nil {
		t.Fatal(err)
	}
	if len(n.sheets) != 1 || n.sheets[0].Rows[0].Name != "круассан с миндалём" || n.sheets[0].Rows[0].Was != nil || k.last().Items[1].Name != "круассан с миндалём" {
		t.Errorf("sheets %+v", n.sheets)
	}
}

func TestOneRowOfSeveralIsRemovedAtOnce(t *testing.T) {
	k := dinner()
	if _, err := do(t, mealDesk(t, k, &nutritionist{}, nil), "edit_meal", `{"changes":[{"row":2,"remove":true}]}`); err != nil {
		t.Fatal(err)
	}
	if k.deleted || len(k.last().Items) != 1 {
		t.Errorf("deleted %v, items %+v", k.deleted, k.last().Items)
	}
}
