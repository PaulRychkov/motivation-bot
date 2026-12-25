package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestFoodToldBeforeSleepBelongsToTheDayThatStillLasts(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	told := time.Date(2026, 12, 15, 1, 30, 0, 0, zone)
	log := func(args string) models.MealReport {
		t.Helper()
		forms := &openedForms{}
		srv := httptest.NewServer(forms)
		defer srv.Close()
		tool := NewStatic()
		FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Told: told, Today: "2026-12-14", Now: func() time.Time { return told.Add(time.Minute) }}.addMeal(tool)
		if _, err := logMeal(t, tool, args); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		return forms.meals()[0]
	}
	const food = `"items":[{"name":"плов","amount":""}]}`
	for date, want := range map[string]string{"сегодня": "2026-12-14", "вчера": "2026-12-13", "позавчера": "2026-12-12", "2026-12-15": "2026-12-14", "2026-12-14": "2026-12-14", "2026-12-13": "2026-12-13"} {
		if got := log(`{"date":"` + date + `",` + food).Date; got != want {
			t.Errorf("%s is %s, want %s", date, got, want)
		}
	}
	for _, date := range []string{"", "сегодня"} {
		for clock, want := range map[string]time.Time{
			"01:00": time.Date(2026, 12, 15, 1, 0, 0, 0, zone),
			"23:00": time.Date(2026, 12, 14, 23, 0, 0, 0, zone),
			"14:20": time.Date(2026, 12, 14, 14, 20, 0, 0, zone),
		} {
			if at := log(`{"date":"` + date + `","time":"` + clock + `",` + food).At; at == nil || !at.Equal(want) {
				t.Errorf("%q %s was eaten at %v, want %v", date, clock, at, want)
			}
		}
	}
}

func TestTheLivedClockFollowsTheCalendarByDay(t *testing.T) {
	noon := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	night := time.Date(2026, 12, 15, 1, 30, 0, 0, time.UTC)
	clock := func(at time.Time, today string) time.Time { return LivedClock(func() time.Time { return at }, today)() }
	if got := clock(noon, "2026-12-15"); !got.Equal(noon) {
		t.Errorf("noon became %v", got)
	}
	if got := clock(noon, ""); !got.Equal(noon) {
		t.Errorf("an unknown day changed the clock: %v", got)
	}
	if day, err := ParseDay("завтра", clock(night, "2026-12-14")); err != nil || day != "2026-12-15" {
		t.Errorf("tomorrow is %s, %v", day, err)
	}
}

type judgedMeal struct {
	made     time.Time
	verdicts []models.EstimateVerdict
	then     []models.EstimateVerdict
	check    func(context.Context, models.MealDraft) (models.MealFaults, error)
	revised  int
}

func (j *judgedMeal) tool(t *testing.T, told time.Time) *Static {
	t.Helper()
	const record = "5c1d0f9a-0000-4000-8000-000000000000"
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/open") {
			open := models.OpenEstimate{Record: record, MadeAt: j.made, Verdicts: j.verdicts, Lines: []models.MealLine{{Name: "плов", Grams: 250}, {Name: "компот", Grams: 200}}}
			if j.revised > 0 {
				open.Verdicts = append(open.Verdicts, j.then...)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": open})
			return
		}
		j.revised++
		_ = json.NewEncoder(w).Encode(models.MealRevision{Record: record, Answer: "500 ккал", Card: "card"})
	}))
	t.Cleanup(core.Close)
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := json.Marshal(map[string]any{"items": []map[string]any{{"name": "плов", "grams": 250, "basis": "обычная порция, 250 г; состав: таблица USDA, Pilaf"}, {"name": "компот", "grams": 200, "basis": "200 мл"}}})
		meal := map[string]any{"id": record, "kind": "meal", "data": json.RawMessage(data)}
		if strings.HasSuffix(r.URL.Path, record) {
			_ = json.NewEncoder(w).Encode(meal)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{meal})
	}))
	t.Cleanup(tasks.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Desk: &Desk{}, Told: told, CheckMeal: j.check, Now: func() time.Time { return told.Add(time.Minute) }}.addMeal(tool)
	return tool
}

func TestABotDoesNotJudgeFiguresHeHasNotSeen(t *testing.T) {
	told := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	revise := func(meal *judgedMeal, args string) error {
		_, _, err := meal.tool(t, told).Execute(context.Background(), "revise_meal", json.RawMessage(args))
		return err
	}
	const higher, whole, words = `{"items":[{"name":"плов","verdict":"higher"}]}`, `{"verdict":"lower"}`, `{"items":[{"name":"плов","amount":"большая порция"}]}`
	fresh := &judgedMeal{made: told.Add(30 * time.Second)}
	for _, args := range []string{higher, whole} {
		if err := revise(fresh, args); err == nil || fresh.revised != 0 {
			t.Errorf("%s changed a record made after his words: %v", args, err)
		}
	}
	if err := revise(fresh, words); err != nil || fresh.revised != 1 {
		t.Errorf("his own words about the amount were refused: %v", err)
	}
	seen := &judgedMeal{made: told.Add(-time.Hour), verdicts: []models.EstimateVerdict{{Verdict: "item", Item: "плов", At: told.Add(-time.Minute)}}}
	for _, args := range []string{higher, whole} {
		if err := revise(seen, args); err != nil {
			t.Errorf("%s about a record he saw: %v", args, err)
		}
	}
	answered := &judgedMeal{made: told.Add(-time.Hour), verdicts: []models.EstimateVerdict{{Verdict: "item", Item: "плов", At: told.Add(time.Minute)}}}
	if err := revise(answered, higher); err == nil || answered.revised != 0 {
		t.Errorf("one word of his moved the row twice: %v", err)
	}
	if err := revise(answered, `{"items":[{"name":"компот","verdict":"lower"}]}`); err != nil || answered.revised != 1 {
		t.Errorf("the other food he named was refused: %v", err)
	}
	if err := revise(answered, whole); err != nil {
		t.Errorf("his word about the whole meal was refused after a row: %v", err)
	}
}

func TestARowMovedByHisWordIsNotWeighedAgain(t *testing.T) {
	told := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for verdict, want := range map[models.EstimateVerdict][]string{
		{Verdict: "item", Item: "плов"}:   {"плов"},
		{Verdict: "reread", Item: "плов"}: nil,
		{Verdict: "higher"}:               {"плов", "компот"},
	} {
		var spared []string
		verdict.At = told.Add(30 * time.Second)
		meal := &judgedMeal{made: told.Add(-time.Hour), then: []models.EstimateVerdict{verdict}, check: func(_ context.Context, draft models.MealDraft) (models.MealFaults, error) {
			for _, line := range draft.Lines {
				if line.Judged {
					spared = append(spared, line.Name)
				}
			}
			return models.MealFaults{}, nil
		}}
		if _, _, err := meal.tool(t, told).Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"плов","verdict":"higher"}]}`)); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(spared, want) {
			t.Errorf("%+v: not weighed again %v, want %v", verdict, spared, want)
		}
	}
}

func TestACompositionIsNotTriedOverAndOver(t *testing.T) {
	meal := &judgedMeal{made: time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)}
	tool := meal.tool(t, time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC))
	for i, generic := range []string{"рис с мясом", "рисовая каша", "рагу", "ризотто"} {
		_, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"items":[{"name":"плов","generic":"`+generic+`"}]}`))
		if allowed := i < len(compositionRounds); (err == nil) != allowed {
			t.Errorf("attempt %d: %v", i+1, err)
		}
	}
}
