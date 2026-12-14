package run

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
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

func TestAFormNeedsNoExtraMessageAndNoReview(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, toolCall("log_workout", `{"groups":[{"name":"Бицепс","sets":6}],"started":"9:45","ended":"10:21"}`), openrouter.Message{Content: "ГОТОВО"})
	svc.TasksBase = fakeTasks(t)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: "бицепс 6 подходов, с 9:45 до 10:21"})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if len(core.sent) != 0 || len(llm.asked) != 2 || len(core.ends) != 1 || core.ends[0].Status != models.RunDone {
		t.Fatalf("sent %+v, %d model calls, ends %+v", core.sent, len(llm.asked), core.ends)
	}
	if len(core.forms) != 1 || core.forms[0].Workout == nil || core.forms[0].RunID == nil {
		t.Fatalf("forms %+v", core.forms)
	}
	w := core.forms[0].Workout
	if w.StartedAt == nil || w.StartedAt.UTC().Format("15:04") != "04:45" || w.EndedAt == nil || w.Groups[0].Sets != 6 {
		t.Errorf("workout %+v", w)
	}
	system := llm.asked[0].Messages[0].Content
	for _, want := range []string{"вес 80 кг (14.12)", "Цель дня: 2200 ккал, белок 150 г", "15.12 (вт) — Грудь", "Снизить жир до 15%: сейчас 20%, нужно 15%", "## Спорт"} {
		if !strings.Contains(system, want) {
			t.Errorf("no %q in the prompt", want)
		}
	}
}

func TestWordsAfterAFormAreChecked(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core,
		toolCall("ask_choice", `{"question":"Что завтра?","options":["Зал","Бег"]}`),
		openrouter.Message{Content: "По журналу зал был вчера, поэтому советую пробежку."}, openrouter.Message{Content: "ГОТОВО"})
	svc.TasksBase = fakeTasks(t)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: "что делать завтра?"})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if len(llm.asked) != 3 || len(core.sent) != 1 || core.sent[0].Text != "По журналу зал был вчера, поэтому советую пробежку." {
		t.Errorf("%d model calls, sent %+v", len(llm.asked), core.sent)
	}
}

func TestWordsThatRepeatTheFormAreNotSent(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core,
		toolCall("ask_choice", `{"question":"Что завтра?","options":["Зал","Бег"]}`),
		openrouter.Message{Content: "Отметь в форме, что завтра: зал или бег."})
	svc.TasksBase = fakeTasks(t)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: "что делать завтра?"})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if len(llm.asked) != 2 || len(core.sent) != 0 {
		t.Errorf("%d model calls, sent %+v", len(llm.asked), core.sent)
	}
}
