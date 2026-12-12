package scenario

import (
	"context"
	"os"
	"path/filepath"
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

// TestLaunchRelativeBinaries starts prebuilt binaries given as ./name from the current directory, as
// deploy/vm/scenarios.sh does. It needs SCENARIO_TASKS_BIN and SCENARIO_POMODORO_BIN.
func TestLaunchRelativeBinaries(t *testing.T) {
	tasksBin, pomoBin := os.Getenv("SCENARIO_TASKS_BIN"), os.Getenv("SCENARIO_POMODORO_BIN")
	if tasksBin == "" || pomoBin == "" {
		t.Skip("нет SCENARIO_TASKS_BIN и SCENARIO_POMODORO_BIN")
	}
	dir := t.TempDir()
	for name, src := range map[string]string{"tasks": tasksBin, "pomo": pomoBin} {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	svc, err := Launch(ctx, LaunchOptions{TasksBin: "./tasks", PomodoroBin: "./pomo"})
	if err != nil {
		t.Fatal(err)
	}
	svc.Close()
}
