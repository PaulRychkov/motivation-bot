package run

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"time"

	bot "github.com/PaulRychkov/motivation-bot"
	"github.com/PaulRychkov/motivation-bot/internal/agent/helper"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestDialogSourcesGiveFullToolset(t *testing.T) {
	s := &Service{TasksBase: "http://tasks", PomodoroBase: "http://pomodoro", Cfg: config.Config{StudyURL: "http://study"}}
	defs := tools.NewCombined(s.dialogSources(1, s.hoursIn("Europe/Moscow", models.DaySnapshot{}))...).Definitions(context.Background())
	have := map[string]bool{}
	for _, d := range defs {
		have[d.Function.Name] = true
	}
	for _, name := range []string{
		"get_profile", "update_profile", "get_day_report", "save_note", "get_journal", "read_chat",
		"tasks_list_day", "tasks_find", "tasks_create_task", "tasks_update_task", "tasks_delete_task", "tasks_mark",
		"pomodoro_status", "pomodoro_start", "pomodoro_control", "pomodoro_plan", "pomodoro_update_settings", "study_overview",
	} {
		if !have[name] {
			t.Fatalf("в диалоге нет инструмента %s", name)
		}
	}

	bare := &Service{}
	for _, d := range tools.NewCombined(bare.dialogSources(1, bare.hoursIn("", models.DaySnapshot{}))...).Definitions(context.Background()) {
		if strings.HasPrefix(d.Function.Name, "tasks_") || strings.HasPrefix(d.Function.Name, "pomodoro_") || strings.HasPrefix(d.Function.Name, "study_") {
			t.Fatalf("без адресов сервисов их инструменты не нужны: %s", d.Function.Name)
		}
	}
}

func TestEditingIsOfferedOnlyWhenThereIsSomethingToEdit(t *testing.T) {
	deleted := time.Now()
	cases := []struct {
		name    string
		history []models.DialogMessage
		want    bool
	}{
		{"пусто", nil, false},
		{"только Павел", []models.DialogMessage{{Role: models.RoleUser}}, false},
		{"сообщение бота удалено", []models.DialogMessage{{Role: models.RoleAssistant, DeletedAt: &deleted}}, false},
		{"бот писал", []models.DialogMessage{{Role: models.RoleUser}, {Role: models.RoleAssistant}}, true},
	}
	for _, c := range cases {
		if got := wrote(c.history); got != c.want {
			t.Fatalf("%s: %v", c.name, got)
		}
	}
}

func TestClockInUsesZoneAndFallsBack(t *testing.T) {
	at := time.Date(2026, 12, 11, 22, 30, 0, 0, time.UTC)
	s := &Service{Now: func() time.Time { return at }}
	if got := s.clockIn("Europe/Moscow")(); got.Format("2006-01-02 15:04") != "2026-12-12 01:30" {
		t.Fatalf("время в зоне пользователя: %s", got)
	}
	if got := s.clockIn("Nowhere/Bad")(); !got.Equal(at) {
		t.Fatalf("плохая зона: %s", got)
	}
}

func TestDateContextNamesDays(t *testing.T) {
	got := dateContext(time.Date(2026, 12, 11, 9, 5, 0, 0, time.UTC), "2026-12-11")
	for _, want := range []string{"09:05, пятница (2026-12-11)", "суббота 2026-12-12", "четверг 2026-12-17"} {
		if !strings.Contains(got, want) {
			t.Fatalf("нет %q в %q", want, got)
		}
	}
	if strings.Contains(got, "не ложился") {
		t.Fatalf("днём сказано, что он не ложился: %q", got)
	}
}

func TestEveryToolAndSkillIsDescribedInRussianInTheWorkLog(t *testing.T) {
	library, err := skills.Load(bot.SkillsFS)
	if err != nil {
		t.Fatal(err)
	}
	knowledge, err := tools.LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(bot.SkillsFS, "*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("навыки не найдены: %v", err)
	}
	var skillNames []string
	for _, file := range files {
		skillNames = append(skillNames, strings.TrimSuffix(file, ".md"))
	}
	s := &Service{TasksBase: "http://tasks", PomodoroBase: "http://pomodoro", Skills: library, Knowledge: knowledge, Research: tools.NewResearch("")}
	accept := func(string) error { return nil }
	source := s.dialogTools(tools.FormScope{ChatID: 1}, s.hoursIn("Europe/Moscow", models.DaySnapshot{}), accept)
	var defs []openrouter.Tool
	box := library.Box(source)
	defs = append(defs, box.Definitions(context.Background())...)
	for _, name := range skillNames {
		if _, _, err := box.Execute(context.Background(), skills.OpenTool, json.RawMessage(`{"name":"`+name+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	defs = append(defs, box.Definitions(context.Background())...)
	defs = append(defs, (&helper.Helper{}).Source().Definitions(context.Background())...)
	seen := map[string]bool{}
	for _, d := range defs {
		seen[d.Function.Name] = true
	}
	for _, name := range []string{skills.OpenTool, "get_day_report", "ask_choice", "edit_message", "tasks_create_task", "pomodoro_start", "log_meal", helper.Tool} {
		if !seen[name] {
			t.Fatalf("в наборе нет инструмента %s, проверка ничего не стоит", name)
		}
	}
	if gaps := worklog.Gaps(defs); len(gaps) > 0 {
		t.Fatalf("в журнале работы нет описания по-русски:\n%s", strings.Join(gaps, "\n"))
	}
	for _, name := range skillNames {
		if worklog.SkillTitle(name) == name {
			t.Fatalf("у навыка %s нет русского названия", name)
		}
	}
}
