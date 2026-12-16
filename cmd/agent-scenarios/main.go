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
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/scenario"
	"github.com/PaulRychkov/motivation-bot/internal/config"
)

func main() {
	tasksSrc := flag.String("tasks-src", "../task-planner", "task-planner checkout (its backend is built and started)")
	pomoSrc := flag.String("pomodoro-src", "../pomodoro", "pomodoro checkout (its uitest-server is built and started)")
	tasksBin := flag.String("tasks-bin", "", "prebuilt tasks backend binary instead of -tasks-src")
	pomoBin := flag.String("pomodoro-bin", "", "prebuilt pomodoro uitest-server binary instead of -pomodoro-src")
	only := flag.String("only", "", "run only scenarios whose name contains one of these texts, separated by commas")
	ideal := flag.Bool("ideal", false, "use the scripted model instead of the real one (checks the harness itself)")
	model := flag.String("model", "", "model id (default LLM_MODEL from the environment or config)")
	timeout := flag.Duration("timeout", 30*time.Minute, "overall time limit")
	stopAfter := flag.Int("stop-after", 5, "stop after this many failed scenarios (0 runs all)")
	dialog := flag.String("dialog", "", "JSON file with dialogs to play instead of the built-in set; prints every reply and tool call in full")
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

	var llm *openrouter.Client
	if !*ideal {
		llm = openrouter.New(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL)
		llm.ReasoningEffort, llm.Interchangeable = cfg.LLMReasoningEffort, cfg.DialogModels()
		if err := preflight(ctx, llm, *model, cfg.OpenRouterBaseURL); err != nil {
			fail("%v", err)
		}
	}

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
		opts.LLM, opts.StepTimeout = llm, time.Duration(cfg.LLMTimeoutSec)*time.Second
		opts.Log = warnings()
	}
	stack, err := scenario.NewStack(opts)
	if err != nil {
		fail("стек не собрался: %v", err)
	}
	defer stack.Close()

	set := scenario.Scenarios()
	if *dialog != "" {
		if set, err = scenario.ReadDialogs(*dialog); err != nil {
			fail("диалоги не прочитаны: %v", err)
		}
	}
	var picked []scenario.Scenario
	for _, sc := range set {
		if chosen(sc.Name, *only) {
			picked = append(picked, sc)
		}
	}
	if len(picked) == 0 {
		fail("нет сценариев по фильтру %q", *only)
	}
	fmt.Printf("модель %s, сценариев %d\n", opts.Model, len(picked))

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	failed := 0
	results := scenario.Run(runCtx, stack, picked, *ideal, func(r scenario.Result) {
		if r.Passed() {
			fmt.Printf("ok   %s\n", r.Name)
			return
		}
		fmt.Printf("FAIL %s\n", r.Name)
		for i, p := range r.Problems {
			if i == 3 {
				fmt.Printf("     ! … ещё %d\n", len(r.Problems)-3)
				break
			}
			fmt.Printf("     ! %s\n", p)
		}
		failed++
		if *stopAfter > 0 && failed >= *stopAfter {
			fmt.Printf("остановлено после %d проваленных сценариев (-stop-after)\n", failed)
			stop()
		}
	})
	fmt.Println()
	if *dialog != "" {
		played, err := scenario.WriteDialogs(results)
		if err != nil {
			fail("диалоги не записаны: %v", err)
		}
		fmt.Println(played)
	} else {
		fmt.Println(scenario.Report(results))
	}
	for _, r := range results {
		if !r.Passed() {
			stack.Close()
			svc.Close()
			os.Exit(1)
		}
	}
}

func warnings() *zap.Logger {
	cfg := zap.NewDevelopmentConfig()
	cfg.Level = zap.NewAtomicLevelAt(zap.WarnLevel)
	cfg.DisableStacktrace = true
	log, err := cfg.Build()
	if err != nil {
		return zap.NewNop()
	}
	return log
}

// preflight asks the model one short question, so a wrong address, key, model id or a blocked network shows
// up in seconds with the real error instead of as a failure of every scenario.
func preflight(ctx context.Context, llm *openrouter.Client, model, baseURL string) error {
	pctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	start := time.Now()
	msg, err := llm.Chat(pctx, openrouter.ChatRequest{
		Model:     model,
		Messages:  []openrouter.Message{{Role: "user", Content: "Ответь одним словом: готов."}},
		MaxTokens: 1000,
	})
	if err != nil {
		return fmt.Errorf("модель %s через %s не отвечает (%.0fs): %v", model, hostOf(baseURL), time.Since(start).Seconds(), err)
	}
	fmt.Printf("модель отвечает за %.1fs: %q (finish %s, reasoning %d симв.)\n", time.Since(start).Seconds(),
		oneLine(msg.Content, 80), msg.FinishReason, len([]rune(msg.Reasoning)))
	if strings.TrimSpace(msg.Content) == "" {
		return fmt.Errorf("модель %s ответила пустым текстом (finish %s, reasoning %d симв.)", model, msg.FinishReason, len([]rune(msg.Reasoning)))
	}
	return nil
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func oneLine(s string, max int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return string(r)
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(2)
}

func chosen(name, only string) bool {
	return only == "" || slices.ContainsFunc(strings.Split(only, ","), func(part string) bool { return strings.Contains(name, strings.TrimSpace(part)) })
}
