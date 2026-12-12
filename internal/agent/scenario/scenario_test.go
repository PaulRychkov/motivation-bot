package scenario

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestScenariosIdeal plays every scenario with the scripted model against real tasks and pomodoro services.
// It needs the services: either running (SCENARIO_TASKS_URL, SCENARIO_POMODORO_URL) or source checkouts to build
// and start (SCENARIO_TASKS_SRC, SCENARIO_POMODORO_SRC). Without them it is skipped.
func TestScenariosIdeal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tasksURL, pomoURL := os.Getenv("SCENARIO_TASKS_URL"), os.Getenv("SCENARIO_POMODORO_URL")
	if tasksURL == "" || pomoURL == "" {
		tasksSrc, pomoSrc := os.Getenv("SCENARIO_TASKS_SRC"), os.Getenv("SCENARIO_POMODORO_SRC")
		if tasksSrc == "" || pomoSrc == "" {
			t.Skip("нет сервисов: задай SCENARIO_TASKS_URL и SCENARIO_POMODORO_URL или SCENARIO_TASKS_SRC и SCENARIO_POMODORO_SRC")
		}
		svc, err := Launch(ctx, LaunchOptions{TasksSrc: tasksSrc, PomodoroSrc: pomoSrc})
		if err != nil {
			t.Fatal(err)
		}
		defer svc.Close()
		tasksURL, pomoURL = svc.TasksURL, svc.PomodoroURL
	}
	s, err := NewStack(Options{TasksURL: tasksURL, PomodoroURL: pomoURL, Model: "ideal"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	results := Run(ctx, s, Scenarios(), true, nil)
	report := Report(results)
	for _, r := range results {
		if !r.Passed() {
			t.Errorf("сценарий «%s» не прошёл:\n%s", r.Name, report)
			break
		}
	}
	if len(results) < 20 {
		t.Errorf("сценариев %d, нужно не меньше 20", len(results))
	}
	t.Log("\n" + report)
}
