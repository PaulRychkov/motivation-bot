package helper

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
)

const Tool = "delegate"

const (
	Done    = "ok"
	Nothing = "not_found"
	Failed  = "failed"

	mainReserve = 45 * time.Second
	leastTime   = 10 * time.Second
	temperature = 0.1
	takeOver    = "сделай это сам своими инструментами"
)

var readable = []string{
	"body_overview", "food_search", "get_day_report", "get_effectiveness_stats", "get_journal", "get_phone_activity",
	"get_profile", "health_knowledge", "list_goals", "list_pending_interventions", "list_recent_interventions", "meals_of_day",
	"nutrition_overview", "pomodoro_activity", "pomodoro_get_settings", "pomodoro_sessions", "pomodoro_status",
	"read_chat", "sport_overview", "study_overview", "tasks_find", "tasks_list_day",
}

type Config struct {
	Model       string
	Vision      string
	Steps       int
	Timeout     time.Duration
	MaxTokens   int
	TokenBudget int
	Calls       int
}

type Report struct {
	Status  string   `json:"status"`
	Answer  string   `json:"answer,omitempty"`
	Facts   []string `json:"facts,omitempty"`
	Missing string   `json:"missing,omitempty"`
}

type Helper struct {
	Config
	LLM    react.LLM
	Prompt string
	Read   tools.Source
	Photos func(ctx context.Context) ([]string, error)
	Step   func(react.Step)
	Now    func() time.Time

	mu    sync.Mutex
	calls int
}

func (h *Helper) Source() *tools.Static {
	s := tools.NewStatic()
	s.Add(Tool,
		"Поручить помощнику — быстрой модели — одну подзадачу только на чтение: свести длинную ленту активности, журнала или переписки, найти запись за прошлые дни, выбрать и посчитать строки из большого ответа, рассмотреть присланное сейчас фото (photos=true: сам ты картинок не видишь). Переписку с Павлом помощник не знает, поэтому в task напиши всё нужное, включая даты. Он ничего не меняет и не решает: выводы, ответ и записи — за тобой. То, что решается одним твоим вызовом, не поручай.",
		map[string]any{
			"type":     "object",
			"required": []string{"task"},
			"properties": map[string]any{
				"task":   map[string]any{"type": "string", "description": "что найти или свести, за какие даты и в каком виде вернуть"},
				"photos": map[string]any{"type": "boolean", "description": "true — дать помощнику фото из этого сообщения"},
			},
		},
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Task   string `json:"task"`
				Photos bool   `json:"photos"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return "", errors.New("невалидные аргументы: " + err.Error())
			}
			if in.Task = strings.TrimSpace(in.Task); in.Task == "" {
				return "", errors.New("task: опиши подзадачу")
			}
			return tools.MustJSON(h.Run(ctx, in.Task, in.Photos)), nil
		})
	return s
}

func failed(why string) Report {
	return Report{Status: Failed, Answer: takeOver, Missing: "помощник не справился: " + why}
}

func (h *Helper) taken() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	return h.Calls > 0 && h.calls > h.Calls
}

func (h *Helper) Run(ctx context.Context, task string, photos bool) Report {
	if h.taken() {
		return failed("поручения на этот ответ закончились")
	}
	left := h.Timeout
	if deadline, ok := ctx.Deadline(); ok {
		left = min(left, time.Until(deadline)-mainReserve)
	}
	if left < leastTime {
		return failed("на это не осталось времени")
	}
	ctx, cancel := context.WithTimeout(ctx, left)
	defer cancel()

	ask, model := openrouter.Message{Role: "user", Content: task}, h.Model
	if photos {
		if h.Photos == nil {
			return failed("фото в этом сообщении нет")
		}
		images, err := h.Photos(ctx)
		if err != nil {
			return failed(err.Error())
		}
		ask.Images, model = images, cmp.Or(h.Vision, h.Model)
	}
	spent := &meter{llm: h.LLM, budget: h.TokenBudget}
	engine := react.Engine{
		LLM: spent, Model: model, MaxIterations: h.Steps, StepTimeout: left, FinalReserve: left / 4,
		Temperature: openrouter.Float(temperature), MaxTokens: h.MaxTokens,
	}
	system := h.Prompt
	if h.Now != nil {
		system += "\n\nСейчас " + h.Now().Format("2006-01-02 15:04") + "."
	}
	text, err := engine.RunHooked(ctx, only{h.Read}, []openrouter.Message{{Role: "system", Content: system}, ask}, react.Hooks{Step: h.Step})
	if cause := cmp.Or(spent.err, err); cause != nil {
		return failed(worklog.LLMError(cause.Error()))
	}
	return parse(text)
}

func parse(text string) Report {
	text = strings.TrimSpace(text)
	var r Report
	if from, to := strings.Index(text, "{"), strings.LastIndex(text, "}"); from >= 0 && to > from && json.Unmarshal([]byte(text[from:to+1]), &r) == nil {
		switch {
		case strings.TrimSpace(r.Answer) != "" || len(r.Facts) > 0:
			r.Status = Done
			return r
		case strings.TrimSpace(r.Missing) != "":
			r.Status = Nothing
			return r
		}
	}
	if text == "" {
		return failed("пустой ответ")
	}
	return Report{Status: Done, Answer: text}
}

type meter struct {
	llm    react.LLM
	budget int
	spent  int
	err    error
}

func (m *meter) Chat(ctx context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	if m.budget > 0 && m.spent >= m.budget && len(in.Tools) > 0 {
		in.ToolChoice = "none"
	}
	msg, err := m.llm.Chat(ctx, in)
	m.spent += msg.Usage.PromptTokens + msg.Usage.CompletionTokens
	m.err = err
	return msg, err
}

type only struct{ src tools.Source }

func (o only) Definitions(ctx context.Context) []openrouter.Tool {
	var out []openrouter.Tool
	for _, d := range o.src.Definitions(ctx) {
		if slices.Contains(readable, d.Function.Name) {
			out = append(out, d)
		}
	}
	return out
}

func (o only) Execute(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if !slices.Contains(readable, name) {
		return "", false, nil
	}
	return o.src.Execute(ctx, name, args)
}
