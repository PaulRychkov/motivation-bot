package run

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func fakeTasks(t *testing.T) string {
	t.Helper()
	answers := map[string]string{
		"/api/v1/body":               `{"weight":{"at":"2026-12-14T05:00:00Z","value":80},"fat":{"at":"2026-12-14T05:00:00Z","value":20},"tdee":2700,"fat_mass":16,"dry_lean":64,"history":{}}`,
		"/api/v1/goals":              `[{"id":"5a5b5c5d-0000-4000-8000-000000000000","data":{},"goal":{"title":"Снизить жир до 15%","status":"active","unit":"%","current":20,"target":15,"log":[]}}]`,
		"/api/v1/nutrition/overview": `{"targets":{"values":{"kcal":2200,"protein":150}},"days":[]}`,
		"/api/v1/sport/summary":      `{"next":{"date":"2026-12-15","title":"Грудь"}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, ok := answers[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestAFormNeedsNoExtraMessage(t *testing.T) {
	for _, word := range []string{"ГОТОВО", ""} {
		core := &fakeCore{}
		svc, llm, _ := stand(t, core, toolCall("show_workout_form", `{"date":"сегодня"}`), openrouter.Message{Content: word})
		svc.TasksBase = fakeTasks(t)
		tell(t, svc, "покажи форму тренировки")
		settle(t, svc)
		if len(core.sent) != 0 || len(llm.asked) != 2 || len(core.ends) != 1 || core.ends[0].Status != models.RunDone || core.orders[0].Status != models.OrderAnswered {
			t.Fatalf("%q: sent %+v, %d model calls, ends %+v", word, core.sent, len(llm.asked), core.ends)
		}
		if len(core.forms) != 1 || core.forms[0].Workout == nil || !core.forms[0].Workout.Ask || core.forms[0].RunID == nil {
			t.Fatalf("forms %+v", core.forms)
		}
	}
}

func TestTheModelKnowsHisDataBeforeItAnswers(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{}, openrouter.Message{Content: "Завтра грудь."})
	svc.TasksBase = fakeTasks(t)
	tell(t, svc, "что завтра?")
	settle(t, svc)
	msgs := llm.asked[0].Messages
	state := msgs[len(msgs)-2]
	for _, want := range []string{"вес 80 кг (14.12)", "Цель дня: 2200 ккал, белок 150 г", "15.12 (вт) — Грудь", "Снизить жир до 15%: сейчас 20%, нужно 15%", "За 2026-12-14 еда не записана."} {
		if !strings.Contains(state.Content, want) {
			t.Errorf("no %q in the state:\n%s", want, state.Content)
		}
	}
	if !strings.Contains(msgs[0].Content, "- sport — ") {
		t.Error("the catalogue of skills is not in the instruction")
	}
}

func TestAQuestionWithButtonsIsShownOnlyWhenItIsNeeded(t *testing.T) {
	question := toolCall("ask_choice", `{"question":"Что завтра?","options":["Зал","Бег"]}`)
	for name, tc := range map[string]struct {
		verdict string
		says    string
		forms   int
		sent    string
		status  string
	}{
		"needed":   {approved, "ГОТОВО", 1, "", models.OrderOpen},
		"needless": {`{"done":false,"missing":"в плане на завтра зал, спрашивать не нужно"}`, "Завтра зал.", 0, "Завтра зал.", models.OrderAnswered},
	} {
		core := &fakeCore{}
		svc, llm, _ := stand(t, core, question, openrouter.Message{Content: tc.says})
		svc.TasksBase = fakeTasks(t)
		llm.judge = func(matter string) string {
			if strings.Contains(matter, "(вопрос кнопками) Что завтра? (Зал / Бег)") {
				return tc.verdict
			}
			return approved
		}
		tell(t, svc, "что делать завтра?")
		settle(t, svc)
		sent := ""
		for _, m := range core.sent {
			sent += m.Text
		}
		if len(core.forms) != tc.forms || sent != tc.sent || core.orders[0].Status != tc.status || core.orders[0].NextAt != nil {
			t.Errorf("%s: %d forms, sent %q, order %+v", name, len(core.forms), sent, core.orders[0])
		}
	}
}
