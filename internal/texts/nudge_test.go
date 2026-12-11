package texts

import (
	"encoding/json"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type appMinutes struct {
	Label    string `json:"label"`
	Category string `json:"category"`
	Minutes  int    `json:"minutes"`
}

func TestNudgeSaysWhatIsHappeningAndWhatToDo(t *testing.T) {
	cases := []struct {
		context map[string]any
		want    string
	}{
		{map[string]any{"reason": "laptop_rest", "rest_minutes": 25, "activity": "Развлекательное видео", "app": "chrome", "title": "Смешные коты - YouTube", "pending_titles": []string{"Диплом", "Статья"}},
			"Уже 25 мин отдыха за ноутбуком (Развлекательное видео: «Смешные коты - YouTube»). В планах: «Диплом», «Статья». Пора поработать — запусти помидор."},
		{map[string]any{"reason": "laptop_rest", "rest_minutes": 80, "app": "steam"},
			"Уже 1 ч 20 мин отдыха за ноутбуком (steam). Пора поработать — запусти помидор."},
		{map[string]any{"reason": "work_nudge", "distracting_minutes": 18, "top_apps": []appMinutes{{Label: "YouTube", Minutes: 12}, {Label: "Telegram", Minutes: 6}}, "pending_titles": []string{"Диплом"}},
			"За последний час 18 мин в телефоне (YouTube 12 мин, Telegram 6 мин), а помидоров давно не было. В планах: «Диплом». Пора поработать — запусти помидор."},
		{map[string]any{"reason": "stall_nudge", "stall_minutes": 150, "pending_titles": []string{}},
			"Уже 2 ч 30 мин без помидоров. Начни с одного помидора."},
		{map[string]any{"reason": "activity_recent", "recent_minutes": 14, "window_minutes": 30, "top_apps": []appMinutes{{Label: "Shorts", Minutes: 14}}},
			"За последние 30 мин — 14 мин в телефоне (Shorts 14 мин). Отложи его и вернись к делу."},
		{map[string]any{"reason": "activity_persist", "recent_minutes": 9},
			"После прошлого сообщения телефон не отпускает: 9 мин. Отложи его и запусти помидор."},
	}
	for _, c := range cases {
		if got := Nudge(c.context); got != c.want {
			t.Errorf("%v:\n got %q\nwant %q", c.context["reason"], got, c.want)
		}
	}
}

func TestNudgeReadsTheAgentRequestJSON(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"reason": "work_nudge", "distracting_minutes": 7, "top_apps": []appMinutes{{Label: "VK", Minutes: 7}}, "pending_titles": []string{"Отчёт"}})
	var context map[string]any
	if err := json.Unmarshal(raw, &context); err != nil {
		t.Fatal(err)
	}
	if got := Fallback(models.KindQuestion, context); got != "За последний час 7 мин в телефоне (VK 7 мин), а помидоров давно не было. В планах: «Отчёт». Пора поработать — запусти помидор." {
		t.Fatalf("got %q", got)
	}
}

func TestNudgeWithoutFactsKeepsTheGenericQuestion(t *testing.T) {
	if got := Fallback(models.KindQuestion, map[string]any{"reason": "unknown"}); got != FallbackBodies[models.KindQuestion] {
		t.Fatalf("got %q", got)
	}
}
