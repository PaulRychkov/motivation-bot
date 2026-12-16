package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func saidAt(role string, at time.Time, text string) models.DialogMessage {
	return models.DialogMessage{Role: role, Content: &text, CreatedAt: at}
}

func TestTheTopicOutlivesThreeShortMessages(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 44, 0, 0, time.UTC)
	before := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	history := []models.DialogMessage{
		saidAt(models.RoleUser, before(90), "пойду в зал"),
		saidAt(models.RoleUser, before(28), "съел гречку с курицей"),
		saidAt(models.RoleAssistant, before(27), "2640 ккал"),
		saidAt(models.RoleUser, before(20), "меньше"),
		saidAt(models.RoleUser, before(10), "ещё"),
		saidAt(models.RoleUser, before(5), "34"),
		saidAt(models.RoleAssistant, before(4), "Записать тренировку?"),
		saidAt(models.RoleUser, now, "меньше"),
	}
	heard := listen(now, "меньше", history)
	about := strings.Join(heard.about(""), "|")
	if !strings.Contains(about, "гречку") || strings.Contains(about, "зал") {
		t.Fatalf("the topic is %q", about)
	}
	if !strings.Contains(strings.Join(heard.spoken(""), "|"), "тренировку?") {
		t.Fatal("an answer to a question of the bot is about the same thing")
	}
	history[6] = saidAt(models.RoleAssistant, before(4), "Завтра тренировка в 7.")
	if strings.Contains(strings.Join(listen(now, "меньше", history).spoken(""), "|"), "тренировка") {
		t.Fatal("a remark of the bot is not a word of the user")
	}
}

func TestCorrectedMealIsAnsweredByItsLineOnly(t *testing.T) {
	const line = "1480 ккал · Б 96 · Ж 45 · У 170"
	now := time.Date(2026, 12, 15, 22, 44, 0, 0, time.UTC)
	meal := react.Step{Kind: react.StepTool, Name: "log_meal", Output: `{"answer":"` + line + `"}`}
	task := react.Step{Kind: react.StepTool, Name: "tasks_create_task", Output: `{"status":"ok"}`}
	read := react.Step{Kind: react.StepTool, Name: "nutrition_overview", Output: `{"answer":"лишнее"}`}
	for name, tc := range map[string]struct {
		asked, final, want string
		steps              []react.Step
		held               bool
	}{
		"only the meal":     {"меньше", "Пересчитал порции, теперь лучше.", line, []react.Step{read, meal}, false},
		"held back once":    {"меньше", "Пересчитал порции, теперь лучше.", line + "\nПересчитал порции, теперь лучше.", []react.Step{meal}, true},
		"a question too":    {"меньше. сколько осталось белка?", "Осталось 40 г белка.", line + "\nОсталось 40 г белка.", []react.Step{meal}, false},
		"another matter":    {"меньше и напомни про воду", "Напоминание поставил на 9:00.", line + "\nНапоминание поставил на 9:00.", []react.Step{meal, task}, false},
		"nothing about it":  {"напомни про воду", "Напоминание поставил на 9:00.", "Напоминание поставил на 9:00.", []react.Step{task}, false},
		"the line is there": {"меньше и напомни про воду", line + "\nНапомню в 9:00.", line + "\nНапомню в 9:00.", []react.Step{meal, task}, false},
	} {
		var done results
		for _, s := range tc.steps {
			done.take(s)
		}
		if got := listen(now, tc.asked, nil).settle(tc.final, done, tc.held); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
