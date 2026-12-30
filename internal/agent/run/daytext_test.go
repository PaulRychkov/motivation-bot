package run

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestRenderDayMarksMovabilityAndEvents(t *testing.T) {
	day := models.DaySnapshot{
		Date: "2026-09-23",
		Now:  "12:05",
		Tasks: []models.DayTask{
			{Title: "Сборы в зал", Kind: models.DayTaskEvent, Start: "06:40", End: "07:00", Status: "pending"},
			{Title: "Работа", Kind: models.DayTaskWindow, Start: "10:00", End: "19:00", RequiresPomodoro: true, Status: "pending"},
			{Title: "Поиск работы", Kind: models.DayTaskEffort, EffortMinutes: 120, ProgressMinutes: 25, RequiresPomodoro: true, Recurrence: "daily", Status: "pending"},
			{Title: "GOROOT", Kind: models.DayTaskEffort, Reschedulable: true, Recurrence: "spaced_repetition", Status: "completed"},
		},
		Pomodoro: &models.PomodoroSummary{Total: 23, Done: 3, Credit: 2.75, ByTask: []models.TaskSlots{{Title: "Поиск работы", Slots: 5, Done: 3}}},
	}
	text := renderDay(day, true)
	for _, want := range []string{
		"06:40–07:00 Сборы в зал — событие без помидоров: помидоры не предлагать, не переносится",
		"10:00–19:00 Работа — рабочее окно",
		"Поиск работы — сделано 25 из 120 мин; ежедневная; не переносится",
		"GOROOT — сделано 0 мин; интервальное повторение; можно перенести — выполнено",
		"пройдено 3 из 23 слотов плана, засчитано 2.75",
		"Поиск работы 5 (сделано 3)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в снимке нет %q:\n%s", want, text)
		}
	}
}

func TestTheEveningPlanDoesNotLookFinished(t *testing.T) {
	text := renderDay(models.DaySnapshot{Date: "2026-12-25", Pomodoro: &models.PomodoroSummary{Planned: 23, Total: 4, Done: 4, Overflow: 12, Credit: 5}}, true)
	if want := "пройдено 4 из 4 слотов плана, засчитано 5, а с начала дня по плану было 23: остальные вышли за окно плана помидоров."; !strings.Contains(text, want) {
		t.Fatalf("no %q in:\n%s", want, text)
	}
}

func TestRenderDayUnavailable(t *testing.T) {
	text := renderDay(models.DaySnapshot{}, false)
	if !strings.Contains(text, "недоступен") || strings.Contains(text, "Помидоры:") {
		t.Fatalf("при недоступном снимке нужна подсказка про инструменты:\n%s", text)
	}
}

func TestRenderDayShowsPlanSlots(t *testing.T) {
	day := models.DaySnapshot{
		Date: "2026-12-12",
		Tasks: []models.DayTask{
			{Title: "Английский", Kind: models.DayTaskEffort, EffortMinutes: 60, TaskID: "task-1", OccurrenceID: "occ-1", Status: "pending"},
			{Title: "Зал", Kind: models.DayTaskEvent, Start: "07:00", End: "08:30", TaskID: "task-2", OccurrenceID: "occ-2", Status: "pending"},
		},
		Pomodoro: &models.PomodoroSummary{Total: 2, Slots: []models.PlanSlot{
			{Idx: 0, Start: "09:00", End: "09:25", Title: "Английский", TaskID: "task-1", FocusMinutes: 25, Done: true},
			{Idx: 1, Start: "09:30", Title: "почта", Window: "Работа", Pinned: true, State: "running"},
		}},
	}
	text := renderDay(day, true)
	for _, want := range []string{
		"Слоты плана помидоров",
		"- #1 09:00–09:25 Английский, 25 мин — сделан\n",
		"- #2 09:30 почта, в окне «Работа» — идёт сейчас, закреплён вручную",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("в снимке нет %q:\n%s", want, text)
		}
	}
	said := renderDayForMessage(day, true)
	if strings.Contains(said, "#1") || strings.Contains(said, "pomodoro_start") || !strings.Contains(said, "- 09:30 почта, в окне «Работа»") {
		t.Errorf("служебные номера попали в сообщение, которое он прочтёт:\n%s", said)
	}
}

func TestTheMorningPlanGetsItsPomodoroLineReady(t *testing.T) {
	slots := []models.PlanSlot{
		{Idx: 0, Start: "06:00", End: "06:23", Title: "почта"},
		{Idx: 1, Start: "08:50", End: "09:13", Title: "почта"},
		{Idx: 2, Start: "09:18", End: "09:41", Title: "отчёт", Overflow: true},
	}
	for name, c := range map[string]struct {
		now  string
		day  models.PomodoroSummary
		want string
	}{
		"nothing is lost":     {"05:50", models.PomodoroSummary{Total: 2, Planned: 2, Slots: slots}, "«Всего 2 помидора, первый — «почта» в 06:00.»"},
		"the first is on":     {"06:10", models.PomodoroSummary{Total: 2, Planned: 2, Slots: slots}, "«Всего 2 помидора, первый — «почта», прямо сейчас.»"},
		"some have run out":   {"07:50", models.PomodoroSummary{Total: 21, Planned: 23, Slots: slots}, "«Всего 21 помидор из 23, остальные сегодня уже не влезают, первый — «почта» в 08:50.»"},
		"the plan is lost":    {"07:50", models.PomodoroSummary{PlanLost: true, Planned: 23}, ""},
		"everything is done":  {"07:50", models.PomodoroSummary{Total: 2, Done: 2, Slots: slots}, ""},
		"no time in the plan": {"07:50", models.PomodoroSummary{Total: 1, Slots: slots[2:]}, "«Всего 1 помидор.»"},
	} {
		t.Run(name, func(t *testing.T) {
			got := renderDayForMessage(models.DaySnapshot{Date: "2026-12-29", Now: c.now, Pomodoro: &c.day}, true)
			if c.want == "" && strings.Contains(got, "Строка о помидорах") || !strings.Contains(got, c.want) {
				t.Errorf("want %q in\n%s", c.want, got)
			}
		})
	}
}

func TestRenderDayTellsTheScoreWithoutThePlan(t *testing.T) {
	text := renderDay(models.DaySnapshot{Date: "2026-12-23", Pomodoro: &models.PomodoroSummary{Credit: 11, PlanLost: true}}, true)
	if !strings.Contains(text, "за сегодня засчитано 11. План помидоров сейчас недоступен") || strings.Contains(text, "из 0") {
		t.Errorf("the score is known, the plan is not:\n%s", text)
	}
}

func TestRenderDayTellsFactsAndMissingData(t *testing.T) {
	text := renderDay(models.DaySnapshot{
		Date: "2026-12-13", Now: "14:00", MutedUntil: "16:00",
		Facts:      []string{"Зал — 06:00–07:10 (старт подтверждён)"},
		DataStatus: []string{"телефон: молчит с 12.12 00:02, экран и всё после этого неизвестны"},
	}, true)
	for _, part := range []string{"Что было на самом деле", "- Зал — 06:00–07:10", "Откуда есть данные", "- телефон: молчит с 12.12 00:02", "отключены до 16:00"} {
		if !strings.Contains(text, part) {
			t.Errorf("нет %q в:\n%s", part, text)
		}
	}
}
