package texts

import (
	"encoding/json"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestDeadlineReminderNamesTheTaskAndTime(t *testing.T) {
	cases := []struct {
		context map[string]any
		want    string
	}{
		{map[string]any{"stage": "soon", "task_title": "Сборы в зал", "start_time": "06:40", "minutes_until": 15, "requires_pomodoro": false},
			"Через 15 мин, в 06:40 — «Сборы в зал»."},
		{map[string]any{"stage": "soon", "task_title": "Работа", "start_time": "10:00", "minutes_until": 15, "requires_pomodoro": true},
			"Через 15 мин, в 10:00 — «Работа». Приготовься к первому помидору."},
		{map[string]any{"stage": "start", "task_title": "Работа", "start_time": "10:00", "minutes_until": 0, "requires_pomodoro": true},
			"10:00 — по плану «Работа». Запусти помидор."},
		{map[string]any{"stage": "no_pomodoro", "task_title": "Работа", "start_time": "10:00", "minutes_until": 7, "requires_pomodoro": true},
			"«Работа» по плану с 10:00, прошло 7 мин, а помидор не запущен. Начни с одного помидора."},
		{map[string]any{"stage": "resume", "task_title": "Работа", "start_time": "10:00", "minutes_until": 75, "requires_pomodoro": true},
			"Возвращаемся к задаче «Работа» (по плану с 10:00). Запусти помидор."},
		{map[string]any{"task_title": "Отчёт", "target_date": "2026-12-12", "reason": "дедлайн задачи"},
			"Срок задачи «Отчёт» — 12.12. Успеваешь?"},
	}
	for _, c := range cases {
		if got := DeadlineReminder(c.context); got != c.want {
			t.Errorf("%v:\n got %q\nwant %q", c.context, got, c.want)
		}
	}
}

func TestDeadlineReminderReadsDecodedJSON(t *testing.T) {
	var context map[string]any
	if err := json.Unmarshal([]byte(`{"stage":"soon","task_title":"Работа","start_time":"10:00","minutes_until":75,"requires_pomodoro":false}`), &context); err != nil {
		t.Fatal(err)
	}
	if got := DeadlineReminder(context); got != "Через 1 ч 15 мин, в 10:00 — «Работа»." {
		t.Fatalf("got %q", got)
	}
}

func TestFallbackNeverSendsANamelessReminder(t *testing.T) {
	if got := Fallback(models.KindDeadlineReminder, map[string]any{"task_title": "Зал", "start_time": "07:10", "stage": "soon", "minutes_until": 5}); got == FallbackBodies[models.KindDeadlineReminder] {
		t.Fatalf("a reminder with a task fell back to the generic text: %q", got)
	}
	if got := Fallback(models.KindQuestion, nil); got != FallbackBodies[models.KindQuestion] {
		t.Fatalf("other kinds keep their text: %q", got)
	}
}
