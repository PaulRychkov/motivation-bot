// Command agent-scenarios plays the Russian scenario set against the bot's agent loop with the real model.
//
// It starts throwaway copies of the tasks backend and the pomodoro uitest-server (built from their checkouts),
// runs core in-process on a temporary SQLite database, and talks to the model configured by
// OPENROUTER_API_KEY, OPENROUTER_BASE_URL and LLM_MODEL. No real data is touched.
//
//	OPENROUTER_API_KEY=... go run ./cmd/agent-scenarios -tasks-src ../task-planner -pomodoro-src ../pomodoro
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/scenario"
	"github.com/PaulRychkov/motivation-bot/internal/config"
)

func main() {
	tasksSrc := flag.String("tasks-src", "../task-planner", "task-planner checkout (its backend is built and started)")
	pomoSrc := flag.String("pomodoro-src", "../pomodoro", "pomodoro checkout (its uitest-server is built and started)")
	tasksBin := flag.String("tasks-bin", "", "prebuilt tasks backend binary instead of -tasks-src")
	pomoBin := flag.String("pomodoro-bin", "", "prebuilt pomodoro uitest-server binary instead of -pomodoro-src")
	only := flag.String("only", "", "run only scenarios whose name contains this text")
	ideal := flag.Bool("ideal", false, "use the scripted model instead of the real one (checks the harness itself)")
	model := flag.String("model", "", "model id (default LLM_MODEL from the environment or config)")
	timeout := flag.Duration("timeout", 30*time.Minute, "overall time limit")
	flag.Parse()

	cfg := config.Load()
	if *model == "" {
		*model = cfg.LLMModel
	}
	if !*ideal && cfg.OpenRouterAPIKey == "" {
		fail("нет OPENROUTER_API_KEY в окружении (или запусти с -ideal)")
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	svc, err := scenario.Launch(ctx, scenario.LaunchOptions{
		TasksBin: *tasksBin, TasksSrc: *tasksSrc, PomodoroBin: *pomoBin, PomodoroSrc: *pomoSrc,
	})
	if err != nil {
		fail("сервисы не стартовали: %v", err)
	}
	defer svc.Close()

	opts := scenario.Options{TasksURL: svc.TasksURL, PomodoroURL: svc.PomodoroURL, Model: *model}
	if *ideal {
		opts.Model = "ideal"
	} else {
		opts.LLM = openrouter.New(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL)
	}
	stack, err := scenario.NewStack(opts)
	if err != nil {
		fail("стек не собрался: %v", err)
	}
	defer stack.Close()

	var picked []scenario.Scenario
	for _, sc := range scenario.Scenarios() {
		if *only == "" || strings.Contains(sc.Name, *only) {
			picked = append(picked, sc)
		}
	}
	if len(picked) == 0 {
		fail("нет сценариев по фильтру %q", *only)
	}
	fmt.Printf("модель %s, сценариев %d\n", opts.Model, len(picked))

	results := scenario.Run(ctx, stack, picked, *ideal, func(r scenario.Result) {
		mark := "ok  "
		if !r.Passed() {
			mark = "FAIL"
		}
		fmt.Printf("%s %s\n", mark, r.Name)
	})
	fmt.Println()
	fmt.Println(scenario.Report(results))
	for _, r := range results {
		if !r.Passed() {
			stack.Close()
			svc.Close()
			os.Exit(1)
		}
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}
