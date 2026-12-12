package run

import (
	"context"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

func TestDialogSourcesGiveFullToolset(t *testing.T) {
	s := &Service{TasksBase: "http://tasks", PomodoroBase: "http://pomodoro"}
	defs := tools.NewCombined(s.dialogSources(1, "Europe/Moscow")...).Definitions(context.Background())
	have := map[string]bool{}
	for _, d := range defs {
		have[d.Function.Name] = true
	}
	for _, name := range []string{
		"get_profile", "get_day_report", "list_recent_interventions",
		"tasks_list_occurrences", "tasks_update_task", "tasks_delete_task", "tasks_update_topic",
		"pomodoro_get_state", "pomodoro_pause", "pomodoro_resume", "pomodoro_start_slot",
		"pomodoro_update_settings", "pomodoro_relabel_session", "pomodoro_assign_preset",
	} {
		if !have[name] {
			t.Fatalf("в диалоге нет инструмента %s", name)
		}
	}

	bare := &Service{}
	for _, d := range tools.NewCombined(bare.dialogSources(1, "")...).Definitions(context.Background()) {
		if strings.HasPrefix(d.Function.Name, "tasks_") || strings.HasPrefix(d.Function.Name, "pomodoro_") {
			t.Fatalf("без адресов сервисов их инструменты не нужны: %s", d.Function.Name)
		}
	}
}

func TestTodayInFallsBackOnBadZone(t *testing.T) {
	if got := todayIn("Nowhere/Bad")(); len(got) != 10 {
		t.Fatalf("дата: %q", got)
	}
}
