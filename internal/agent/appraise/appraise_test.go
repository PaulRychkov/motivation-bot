package appraise

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type model struct {
	mu      sync.Mutex
	asked   []openrouter.ChatRequest
	answers []string
	found   string
	slow    time.Duration
}

func (m *model) ask(ctx context.Context, _ string, req openrouter.ChatRequest) (openrouter.Message, error) {
	m.mu.Lock()
	at := len(m.asked)
	m.asked = append(m.asked, req)
	searched := len(req.Tools) > 0
	own := 0
	for _, r := range m.asked[:at] {
		if len(r.Tools) == 0 {
			own++
		}
	}
	m.mu.Unlock()
	if searched {
		if m.found == "" {
			return openrouter.Message{}, errors.New("поиск не ответил")
		}
		return openrouter.Message{Content: m.found}, nil
	}
	answer := m.answers[min(own, len(m.answers)-1)]
	if answer == "" {
		select {
		case <-ctx.Done():
			return openrouter.Message{}, ctx.Err()
		case <-time.After(m.slow):
			return openrouter.Message{}, errors.New("нет ответа")
		}
	}
	return openrouter.Message{Content: answer}, nil
}

func row(n int, grams, kcal100, protein, fat, carbs float64) string {
	return fmt.Sprintf(`{"n":%d,"grams":%g,"low":%g,"high":%g,"kcal100":%g,"protein100":%g,"fat100":%g,"carbs100":%g,"kcal":%g,"why":"порция %g г"}`, n, grams, grams*0.8, grams*1.2, kcal100, protein, fat, carbs, grams*kcal100/100, grams)
}

func answer(rows ...string) string { return `{"items":[` + strings.Join(rows, ",") + `]}` }

func soup(grams float64) string { return row(1, grams, 50, 4, 2, 4) }

func appraised(t *testing.T, m *model, sheet Sheet) []Portion {
	t.Helper()
	a := Appraiser{Ask: m.ask, Model: "main", Prompt: "Ты нутрициолог", Patience: 2 * time.Second, Grace: 30 * time.Millisecond, Page: menu}
	got, err := a.Appraise(context.Background(), sheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(sheet.Rows) {
		t.Fatalf("%d portions for %d rows", len(got), len(sheet.Rows))
	}
	return got
}

func menu(context.Context, string) (string, string, error) {
	return "Меню", "Круассан, 90 г. Калорийность 420 ккал на 100 г", nil
}

func TestAPageThatDoesNotPrintTheCaloriesIsNotTaken(t *testing.T) {
	own := answer(row(1, 60, 400, 8, 20, 47))
	page := answer(`{"n":1,"grams":90,"kcal100":310,"protein100":8,"fat100":10,"carbs100":47,"kcal":279,"source":"https://cafe.example"}`)
	got := appraised(t, &model{answers: []string{own}, found: page}, Sheet{Said: "круассан", Rows: []Row{{Name: "круассан", Web: true}}})
	if got[0].Grams != 60 || got[0].Source != "" {
		t.Errorf("%+v", got[0])
	}
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.01*max(1, math.Abs(want)) {
		t.Errorf("%s: %.1f, want %.1f", what, got, want)
	}
}

func TestTheMiddleOfThreeOpinionsIsTaken(t *testing.T) {
	m := &model{answers: []string{answer(soup(900)), answer(soup(300)), answer(soup(250))}}
	got := appraised(t, m, Sheet{Said: "суп", Rows: []Row{{Name: "суп"}}})
	near(t, "grams", got[0].Grams, 300)
	if len(m.asked) != Opinions || got[0].Weighed || got[0].Low <= 0 || got[0].High <= got[0].Grams {
		t.Errorf("asked %d times, %+v", len(m.asked), got[0])
	}
}

func TestTwoOpinionsAreEnoughWhenTheThirdIsStuck(t *testing.T) {
	m := &model{answers: []string{answer(soup(300)), answer(soup(280)), ""}, slow: time.Minute}
	began := time.Now()
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "суп"}}})
	if took := time.Since(began); took > time.Second {
		t.Errorf("waited %v for the third opinion", took)
	}
	near(t, "grams", got[0].Grams, 280)
}

func TestWithoutAnyOpinionThereIsAnError(t *testing.T) {
	m := &model{answers: []string{"не знаю"}}
	a := Appraiser{Ask: m.ask, Patience: time.Second}
	if got, err := a.Appraise(context.Background(), Sheet{Rows: []Row{{Name: "суп"}}}); err == nil {
		t.Errorf("an appraisal out of nothing: %+v", got)
	}
	if want := Opinions * opinionTries; len(m.asked) != want {
		t.Errorf("asked %d times, want %d", len(m.asked), want)
	}
}

func TestAnAnswerWithAnotherNumberOfRowsIsAskedAgain(t *testing.T) {
	whole := answer(soup(300), row(2, 100, 200, 5, 5, 34))
	m := &model{answers: []string{answer(soup(300)), answer(soup(300)), answer(soup(300)), whole}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "суп"}, {Name: "хлеб"}}})
	near(t, "bread", got[1].Grams, 100)
}

func TestFaultsAreNamedToTheModelAndCorrected(t *testing.T) {
	wrong := answer(row(1, 500, 380, 75, 7, 5))
	m := &model{answers: []string{wrong, wrong, wrong, answer(row(1, 60, 380, 75, 7, 5))}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "протеин", Said: "45 белка", Told: Told{Named: []portion.StatedNutrient{{Key: portion.Protein, Grams: 45, Word: "белка"}}}}}})
	near(t, "grams", got[0].Grams, 60)
	told := slices.ContainsFunc(m.asked, func(req openrouter.ChatRequest) bool {
		return strings.Contains(req.Messages[len(req.Messages)-1].Content, "он сам назвал 45 г белка, а в строке 375")
	})
	if !told {
		t.Error("the model was not told what is wrong")
	}
}

func TestHisOwnFiguresWinWhateverTheModelAnswers(t *testing.T) {
	stubborn := func(rows ...string) *model { return &model{answers: []string{answer(rows...)}} }
	for name, tc := range map[string]struct {
		row   Row
		said  string
		grams float64
		kcal  float64
	}{
		"grams":           {Row{Name: "доритос", Told: Told{Grams: 40}}, row(1, 90, 500, 6, 26, 58), 40, 200},
		"millilitres":     {Row{Name: "капучино", Told: Told{ML: 300, Poured: 300}}, row(1, 309, 45, 2.5, 2.3, 3.5), 300, 135},
		"protein":         {Row{Name: "протеин", Told: Told{Named: []portion.StatedNutrient{{Key: portion.Protein, Grams: 45, Word: "белка"}}}}, row(1, 200, 380, 75, 7, 5), 60, 228},
		"kcal per 100 g":  {Row{Name: "хлеб", Told: Told{Kcal100: 210}}, row(1, 100, 420, 12, 4, 84), 100, 210},
		"kcal altogether": {Row{Name: "лапша", Told: Told{Kcal: 500}}, row(1, 100, 100, 3, 4, 13), 500, 500},
	} {
		got := appraised(t, stubborn(tc.said), Sheet{Rows: []Row{tc.row}})[0]
		near(t, name+", grams", got.Grams, tc.grams)
		near(t, name+", kcal", got.total(), tc.kcal)
	}
}

func TestADirectionHeNamedIsKeptWhateverTheModelAnswers(t *testing.T) {
	was := &Before{Grams: 200, Kcal: 300}
	m := &model{answers: []string{answer(row(1, 220, 150, 5, 8, 14), row(2, 200, 150, 5, 8, 14))}}
	got := appraised(t, m, Sheet{Said: "кекс завышен, салат занижен", Rows: []Row{{Name: "кекс", Was: was, Want: Lower}, {Name: "салат", Was: was, Want: Higher}}})
	near(t, "cake", got[0].total(), 300*(1-movedByCode))
	near(t, "salad", got[1].total(), 300*(1+movedByCode))
}

func TestAComplaintAboutTheWholeRecordMovesTheWhole(t *testing.T) {
	was := func(kcal float64) *Before { return &Before{Grams: 200, Kcal: kcal} }
	m := &model{answers: []string{answer(row(1, 200, 150, 5, 8, 14), row(2, 100, 200, 5, 10, 22))}}
	got := appraised(t, m, Sheet{Want: Lower, Rows: []Row{{Name: "кекс", Was: was(300)}, {Name: "доритос", Was: was(200), Told: Told{Grams: 100}}}})
	near(t, "the whole", got[0].total()+got[1].total(), 500*(1-movedByCode))
	near(t, "the weight he named", got[1].Grams, 100)
}

func TestImpossibleFoodIsBroughtToTheLimits(t *testing.T) {
	m := &model{answers: []string{answer(`{"n":1,"grams":100,"kcal100":1500,"protein100":60,"fat100":60,"carbs100":60}`)}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "орехи"}}})[0]
	if got.Protein+got.Fat+got.Carbs > macrosMost+0.01 || got.Kcal > kcalMost || got.Low <= 0 || got.High <= 0 {
		t.Errorf("%+v", got)
	}
}

func TestOnlyMarkedRowsAreSearchedAndOnlyAPageIsTaken(t *testing.T) {
	sheet := Sheet{Said: "круассан из кофейни и суп", Rows: []Row{{Name: "круассан", Web: true}, {Name: "суп"}}}
	own := answer(row(1, 60, 400, 8, 20, 47), row(2, 300, 50, 4, 2, 4))
	page := `{"n":1,"grams":90,"kcal100":420,"protein100":8,"fat100":22,"carbs100":47,"kcal":378,"source":"https://cafe.example"}`
	m := &model{answers: []string{own}, found: answer(page, row(2, 900, 50, 4, 2, 4))}
	got := appraised(t, m, sheet)
	near(t, "croissant", got[0].Grams, 90)
	near(t, "soup", got[1].Grams, 300)
	if got[0].Source != "https://cafe.example" || got[1].Source != "" {
		t.Errorf("sources %+v", got)
	}
	searches := 0
	for _, req := range m.asked {
		if len(req.Tools) == 0 {
			continue
		}
		searches++
		if text := req.Messages[len(req.Messages)-1].Content; !strings.Contains(text, "только для строк 1 —") {
			t.Errorf("the search was asked for %q", text)
		}
	}
	if searches != 1 {
		t.Errorf("%d searches", searches)
	}

	m = &model{answers: []string{own}, found: answer(row(1, 500, 400, 8, 20, 47), row(2, 300, 50, 4, 2, 4))}
	near(t, "without a page", appraised(t, m, sheet)[0].Grams, 60)
	m = &model{answers: []string{own}}
	near(t, "without a search", appraised(t, m, sheet)[0].Grams, 60)

	sheet.Rows[0].Web = false
	m = &model{answers: []string{own}, found: own}
	appraised(t, m, sheet)
	if len(m.asked) != Opinions {
		t.Errorf("ordinary food was searched, %d requests", len(m.asked))
	}
}

func TestTheSheetTellsWordsFactsAndWhatWasBefore(t *testing.T) {
	text := Sheet{Earlier: "вчера кекс", Said: "кекс как 4 батончика", Want: Higher, Rows: []Row{{
		Name: "кекс", Told: Told{ML: 300, Poured: 309}, Said: "как 4 батончика", Brand: "Хлебница", Flags: []string{"пп"}, Facts: []string{"страница продукта"}, Low: 100, High: 200,
		Was: &Before{Grams: 60, Kcal: 160, Why: "обычная порция"}, Want: Higher,
	}}}.text()
	for _, want := range []string{
		"## Что он писал раньше\nвчера кекс", "## Что он ответил, увидев запись\nкекс как 4 батончика", "1. кекс (Хлебница), пп — «как 4 батончика»",
		"факт: по фото вес от 100 до 200 г", "факт: страница продукта", "факт: он назвал объём: 300 мл, это 309 г", "было: 60 г, 160 ккал; обычная порция", "он сказал: должно стать больше", "Вся запись (было 160 ккал) должно стать больше.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
}

func TestARecipeAlreadyRecordedIsKept(t *testing.T) {
	recipe := models.Appraisal{Kcal: 250, Protein: 8, Fat: 10, Carbs: 30, Fiber: 4}
	row := Row{Name: "кекс", Said: "как 4 батончика", Recipe: &recipe, Was: &Before{Grams: 100, Kcal: 250}}
	got := answered{Grams: 180, Kcal100: 330, Protein: 12, Fat: 17, Carbs: 32, Kcal: 594}.settled(row)
	if got.Grams != 180 || got.Kcal != 250 || got.Protein != 8 || got.Fat != 10 || got.Carbs != 30 || got.Fiber != 4 {
		t.Errorf("only the portion was corrected: %+v", got)
	}
	if text := (Sheet{Rows: []Row{row}}).text(); !strings.Contains(text, "состав известен, 250 ккал на 100 г") {
		t.Errorf("the model is not told about the recipe:\n%s", text)
	}
}

func TestADishToldTheSameWayIsRecalled(t *testing.T) {
	known := models.Appraisal{Grams: 200, Low: 150, High: 250, Kcal: 120, Protein: 12, Fat: 5, Carbs: 6, Why: "порция столовой"}
	protein := Told{Named: []portion.StatedNutrient{{Key: portion.Protein, Grams: 30, Word: "белка"}}}
	for name, c := range map[string]struct {
		row   Row
		same  bool
		grams float64
	}{
		"the same words":          {same: true, grams: 200},
		"other words":             {},
		"his weight":              {row: Row{Told: Told{Grams: 320}}, grams: 320},
		"his volume":              {row: Row{Told: Told{ML: 300, Poured: 309}}, grams: 309},
		"his protein":             {row: Row{Told: protein}, grams: 250},
		"his protein in a pack":   {row: Row{Told: protein, Packed: true}},
		"his calories":            {row: Row{Told: Told{Kcal: 500}}, same: true},
		"a portion seen on photo": {row: Row{Low: 100, High: 200}, same: true},
	} {
		got, ok := c.row.Recalled(known, c.same)
		if ok != (c.grams > 0) || ok && (got.Grams != c.grams || got.Kcal != 120 || got.Protein != 12) {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
}

func TestTheSearchKnowsWhereHeLives(t *testing.T) {
	var mu sync.Mutex
	searched := ""
	a := Appraiser{Place: "Europe/Paris", Ask: func(_ context.Context, _ string, req openrouter.ChatRequest) (openrouter.Message, error) {
		mu.Lock()
		defer mu.Unlock()
		text := req.Messages[1].Content
		if len(req.Tools) > 0 {
			searched = text
		} else if strings.Contains(text, "Europe/Paris") {
			t.Error("an opinion without a search is asked about the place")
		}
		return openrouter.Message{Content: `{"items":[{"n":1,"grams":90,"kcal100":400,"protein100":8,"fat100":20,"carbs100":47}]}`}, nil
	}}
	if _, err := a.Appraise(context.Background(), Sheet{Said: "круассан", Rows: []Row{{Name: "круассан", Web: true}}}); err != nil || !strings.Contains(searched, "Часовой пояс человека: Europe/Paris") {
		t.Errorf("%v, the search was asked:\n%s", err, searched)
	}
}

func TestFiberAloneGivesEnergy(t *testing.T) {
	bran := answered{Grams: 10, Fiber: 90, Carbs: 5}
	if faults := bran.faults(Row{}); len(faults) == 0 {
		t.Error("pure fiber without energy was accepted")
	}
	if got := bran.settled(Row{}); math.Abs(got.Kcal-190) > 1 {
		t.Errorf("fiber gives %v kcal per 100 g", got.Kcal)
	}
}

func TestTheReasonNamesTheRecordedEnergy(t *testing.T) {
	cases := map[string]string{
		"кусок ~170 ккал на 100 г":                  "кусок 180 ккал на 100 г",
		"на молоке, ≈ 53,5 ккал/100 мл":             "на молоке, 180 ккал/100 мл",
		"обычный выход блюда":                       "обычный выход блюда",
		"не 300 ккал на 100 г, а 180 ккал на 100 г": "не 300 ккал на 100 г, а 180 ккал на 100 г",
	}
	for why, want := range cases {
		p := Portion{}
		p.Kcal, p.Why = 180, why
		if got := explained([]Portion{p})[0].Why; got != want {
			t.Errorf("%q стало %q, нужно %q", why, got, want)
		}
	}
}

func TestWhatHeLeftUneatenIsTakenOffTheNamedWeight(t *testing.T) {
	recipe := models.Appraisal{Kcal: 400, Protein: 6, Fat: 14, Carbs: 60}
	for name, c := range map[string]struct {
		eaten   string
		grams   float64
		weighed bool
	}{"part is left": {`"eaten":0.9,`, 90, false}, "all is eaten": {"", 100, true}} {
		cooked := strings.Replace(row(1, 300, 400, 6, 14, 60), `"n":1,`, `"n":1,`+c.eaten, 1)
		m := &model{answers: []string{answer(cooked)}}
		got := appraised(t, m, Sheet{Rows: []Row{{Name: "лапша", Said: "бульон оставил", Recipe: &recipe, Told: Told{Grams: 100, Partial: true}}}})[0]
		near(t, name, got.Grams, c.grams)
		if got.Weighed != c.weighed || got.Kcal != 400 || len(m.asked) != Opinions || !strings.Contains(m.asked[0].Messages[1].Content, "поставь съеденную долю") {
			t.Errorf("%s: asked %d times, %+v", name, len(m.asked), got)
		}
	}
}

func TestTheStateOfANamedWeightReachesTheModelAndTheResult(t *testing.T) {
	raw := strings.Replace(row(1, 200, 110, 23, 1, 0), `"n":1,`, `"n":1,"weighed_as":"сырой",`, 1)
	m := &model{answers: []string{answer(raw)}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "рыба жареная", Said: "200 г", Told: Told{Grams: 200, Phrase: "пожарил 200 г сырой рыбы"}}}})[0]
	if !strings.Contains(m.asked[0].Messages[1].Content, "этот вес он назвал так: «пожарил 200 г сырой рыбы»") {
		t.Errorf("the model does not see how the weight was told:\n%s", m.asked[0].Messages[1].Content)
	}
	if !strings.HasPrefix(got.Why, "вес он назвал до готовки (сырой)") {
		t.Errorf("the result does not show it: %q", got.Why)
	}
}

func TestAPartlyEatenDishIsRecalledOnlyByTheSameWords(t *testing.T) {
	known := models.Appraisal{Grams: 70, Kcal: 400, Protein: 6, Fat: 14, Carbs: 60}
	row := Row{Told: Told{Grams: 140, Partial: true}}
	if _, ok := row.Recalled(known, false); ok {
		t.Error("other words are recalled")
	}
	if got, ok := row.Recalled(known, true); !ok || got.Grams != 70 {
		t.Errorf("%v %+v", ok, got)
	}
}

func TestOnlyThePartHeSpokeOfChanges(t *testing.T) {
	dish := models.Appraisal{Grams: 300, Low: 250, High: 350, Kcal: 120, Protein: 11, Fat: 3, Carbs: 14}
	answered := strings.Replace(row(1, 240, 110, 8, 3, 17), `"n":1,`, `"n":1,"part":{"was":100,"now":40,"kcal100":165,"protein100":31,"fat100":4,"carbs100":0},`, 1)
	m := &model{answers: []string{answer(answered)}}
	got := appraised(t, m, Sheet{Rows: []Row{{Name: "гречка с мясом", Was: &Before{Grams: 300, Kcal: 360}, Want: Lower, Part: &Part{Name: "мясо", Said: "пара кусочков", Dish: dish}}}})[0]
	near(t, "grams", got.Grams, 240)
	near(t, "kcal", got.total(), 360-60*1.65)
	near(t, "protein", got.Protein*got.Grams/100, 33-60*0.31)
	near(t, "carbs stay", got.Carbs*got.Grams/100, 42)
	if len(m.asked) != Opinions || !strings.Contains(m.asked[0].Messages[1].Content, "меняется только часть «мясо»") {
		t.Errorf("asked %d times:\n%s", len(m.asked), m.asked[0].Messages[1].Content)
	}
}

func TestAPartOfAWeighedDishLeavesTheWeightHeNamed(t *testing.T) {
	dish := models.Appraisal{Grams: 300, Kcal: 120, Protein: 11, Fat: 3, Carbs: 14, Weighed: true}
	got := Part{Name: "мясо", Dish: dish}.applied(partAnswered{Was: 100, Now: 40, Kcal: 165, Protein: 31, Fat: 4})
	near(t, "grams", got.Grams, 300)
	if got.total() >= 360 || !got.Weighed {
		t.Errorf("less meat in the same weight is fewer calories: %+v", got)
	}
}
