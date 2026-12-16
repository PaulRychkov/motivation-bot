package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	bot "github.com/PaulRychkov/motivation-bot"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/foodbench"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "food-bench:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	tsv := flag.String("tsv", "", "таблица блюд: dish_id, mass_g, kcal, protein_g, fat_g, carb_g, ingredients_g")
	images := flag.String("images", "", "папка со снимками <dish_id>.png")
	out := flag.String("out", "food-bench.jsonl", "результаты по блюдам, по строке на блюдо; по ним прогон продолжается")
	raw := flag.String("raw", "food-bench-raw", "папка с сырыми ответами модели по блюдам")
	rpm := flag.Int("rpm", 5, "запросов к модели в минуту")
	model := flag.String("model", cfg.LLMVisionModel, "модель для снимков")
	promptFile := flag.String("prompt", "", "файл промпта вместо встроенного prompts/photo.md")
	tasks := flag.String("tasks", cfg.TasksURL, "адрес tasks-сервиса с таблицей продуктов; пусто — без таблицы")
	only := flag.String("only", "", "только блюда, в идентификаторе которых есть этот текст")
	limit := flag.Int("limit", 0, "не больше стольких блюд (0 — все)")
	replay := flag.Bool("replay", false, "пересчитать по сохранённым ответам без запросов к модели и без записи результатов")
	timeout := flag.Duration("timeout", 6*time.Hour, "общий предел времени")
	flag.Parse()

	if *tsv == "" {
		return errors.New("нужен -tsv")
	}
	if *images == "" && !*replay {
		return errors.New("нужен -images")
	}
	dishes, err := foodbench.ReadDishes(*tsv, *images)
	if err != nil {
		return err
	}
	dishes = pick(dishes, *only, *limit)
	if len(dishes) == 0 {
		return errors.New("в таблице нет подходящих блюд")
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return err
	}
	prompt, err := readPrompt(*promptFile)
	if err != nil {
		return err
	}
	pipe := &foodphoto.Pipeline{
		Tables: tables, Model: *model, Prompt: prompt, MaxTokens: cfg.LLMMaxTokens,
		Pace: foodphoto.NewPacer(*rpm, time.Minute),
	}
	if strings.TrimSpace(*tasks) != "" {
		pipe.Catalogue = foodphoto.Catalogue{Tasks: tasksclient.New(strings.TrimRight(*tasks, "/"))}
	}
	if !*replay {
		if cfg.OpenRouterAPIKey == "" {
			return errors.New("не задан OPENROUTER_API_KEY")
		}
		llm := openrouter.New(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL)
		llm.ReasoningEffort = cfg.LLMReasoningEffort
		callTimeout := time.Duration(cfg.LLMTimeoutSec) * time.Second
		pipe.Ask = func(ctx context.Context, req openrouter.ChatRequest) (openrouter.Message, error) {
			call, cancel := context.WithTimeout(ctx, callTimeout)
			defer cancel()
			return llm.Chat(call, req)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	runner := &foodbench.Runner{Pipe: pipe, Rows: foodbench.Store{Path: *out}, Raw: foodbench.RawStore{Dir: *raw}, Out: os.Stdout, Replay: *replay}
	rows, runErr := runner.Run(ctx, dishes)
	foodbench.Print(os.Stdout, rows)
	if runErr != nil && ctx.Err() != nil {
		fmt.Fprintln(os.Stdout, "\nпрогон прерван, запусти ту же команду, чтобы продолжить с того же места")
		return nil
	}
	return runErr
}

func pick(dishes []foodbench.Dish, only string, limit int) []foodbench.Dish {
	var out []foodbench.Dish
	for _, d := range dishes {
		if only != "" && !strings.Contains(d.ID, only) {
			continue
		}
		out = append(out, d)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out
}

func readPrompt(path string) (string, error) {
	var body []byte
	var err error
	if path != "" {
		body, err = os.ReadFile(path)
	} else {
		body, err = fs.ReadFile(bot.PromptsFS, "photo.md")
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(body)), nil
}
