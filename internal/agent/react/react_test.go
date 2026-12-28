package react

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
)

type mockLLM struct {
	responses []openrouter.Message
	err       error
	requests  []openrouter.ChatRequest
	calls     int
}

func (m *mockLLM) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	m.requests = append(m.requests, in)
	if m.err != nil {
		return openrouter.Message{}, m.err
	}
	if m.calls >= len(m.responses) {
		return m.responses[len(m.responses)-1], nil
	}
	resp := m.responses[m.calls]
	m.calls++
	return resp, nil
}

type mockTools struct {
	defs     []openrouter.Tool
	executed []string
	args     []string
	result   string
	err      error
}

func (m *mockTools) Definitions(context.Context) []openrouter.Tool {
	return m.defs
}

func (m *mockTools) Execute(_ context.Context, name string, args json.RawMessage) (string, bool, error) {
	m.executed = append(m.executed, name)
	m.args = append(m.args, string(args))
	for _, d := range m.defs {
		if d.Function.Name == name {
			return m.result, true, m.err
		}
	}
	return "", false, nil
}

func profileTool() openrouter.Tool {
	return openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{Name: "get_profile"}}
}

func toolCallMsg(id, name, args string) openrouter.Message {
	return openrouter.Message{
		Role: "assistant",
		ToolCalls: []openrouter.ToolCall{{
			ID: id, Type: "function",
			Function: openrouter.ToolCallFunction{Name: name, Arguments: args},
		}},
	}
}

func TestRunDirectAnswer(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Content: "просто ответ"}}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), &mockTools{}, []openrouter.Message{{Role: "user", Content: "привет"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "просто ответ" {
		t.Errorf("ответ = %q", got)
	}
	if len(llm.requests) != 1 {
		t.Errorf("llm вызван %d раз", len(llm.requests))
	}
}

func TestRunToolCallCycle(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("call_1", "get_profile", `{"detail":"full"}`),
		{Role: "assistant", Content: "профиль получен"},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: `{"timezone":"Europe/Moscow"}`}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}

	var steps []openrouter.Message
	got, err := e.Run(context.Background(), tls,
		[]openrouter.Message{{Role: "user", Content: "какая у меня таймзона?"}},
		func(m openrouter.Message) { steps = append(steps, m) })
	if err != nil {
		t.Fatal(err)
	}
	if got != "профиль получен" {
		t.Errorf("ответ = %q", got)
	}
	if len(tls.executed) != 1 || tls.executed[0] != "get_profile" {
		t.Fatalf("executed = %v", tls.executed)
	}
	if tls.args[0] != `{"detail":"full"}` {
		t.Errorf("аргументы tool_call переданы неверно: %s", tls.args[0])
	}

	second := llm.requests[1]
	last := second.Messages[len(second.Messages)-1]
	if last.Role != "tool" || last.ToolCallID != "call_1" || last.Content != `{"timezone":"Europe/Moscow"}` {
		t.Errorf("результат тула не попал в следующий запрос: %+v", last)
	}
	if len(steps) != 3 {
		t.Errorf("onMessage вызван %d раз, ожидалось 3", len(steps))
	}
}

func TestRunLoopEndsWithAnswer(t *testing.T) {
	// The model keeps calling the same tool: the repeat is not executed again and the answer is asked for without tools.
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("call_x", "get_profile", `{}`),
		toolCallMsg("call_y", "get_profile", `{}`),
		{Role: "assistant", Content: "таймзона Москва"},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: "{}"}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}

	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "зациклись"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "таймзона Москва" {
		t.Errorf("ответ = %q", got)
	}
	if len(tls.executed) != 1 {
		t.Errorf("повтор выполнен заново: %v", tls.executed)
	}
	last := llm.requests[len(llm.requests)-1]
	if last.ToolChoice != "none" {
		t.Errorf("финальный запрос должен быть без инструментов, tool_choice = %v", last.ToolChoice)
	}
}

func TestRunIterationLimitAsksForAnswer(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("c1", "get_profile", `{"a":1}`),
		toolCallMsg("c2", "get_profile", `{"a":2}`),
		{Role: "assistant", Content: "итог"},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: "{}"}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 2, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil || got != "итог" {
		t.Fatalf("got %q, %v", got, err)
	}
	if len(llm.requests) != 3 {
		t.Errorf("llm вызван %d раз, ожидалось 3", len(llm.requests))
	}
}

func TestRunEmptyFinalAfterTool(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("c1", "tasks_create_task", `{"title":"зал"}`),
		{Role: "assistant", Content: ""},
		{Role: "assistant", Content: "Добавил «зал»."},
	}}
	tls := &mockTools{defs: []openrouter.Tool{namedTool("tasks_create_task")}, result: `{"status":"создана"}`}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	var steps []openrouter.Message
	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "добавь зал"}},
		func(m openrouter.Message) { steps = append(steps, m) })
	if err != nil || got != "Добавил «зал»." {
		t.Fatalf("got %q, %v", got, err)
	}
	if steps[len(steps)-1].Content != got {
		t.Errorf("финальный ответ не сохранён: %+v", steps[len(steps)-1])
	}
}

func TestRunSummaryWhenModelSilent(t *testing.T) {
	llm := &scriptLLM{steps: []func(openrouter.ChatRequest) (openrouter.Message, error){
		func(openrouter.ChatRequest) (openrouter.Message, error) {
			return toolCallMsg("c1", "tasks_create_task", `{"title":"зал"}`), nil
		},
		func(openrouter.ChatRequest) (openrouter.Message, error) {
			return openrouter.Message{}, fmt.Errorf("502")
		},
		func(openrouter.ChatRequest) (openrouter.Message, error) {
			return openrouter.Message{}, fmt.Errorf("502")
		},
		func(openrouter.ChatRequest) (openrouter.Message, error) {
			return openrouter.Message{}, fmt.Errorf("502")
		},
	}}
	tls := &mockTools{defs: []openrouter.Tool{namedTool("tasks_create_task")}, result: `{"status":"создана"}`}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "добавь зал"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Готово: создал задачу." {
		t.Errorf("ответ = %q", got)
	}
}

func TestRunNoAnswer(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Content: "  <think>хм</think> "}}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second}
	_, err := e.Run(context.Background(), &mockTools{}, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("ожидался ErrNoAnswer, получено %v", err)
	}
}

func TestRunTextToolCalls(t *testing.T) {
	cases := []string{
		`<tool_call>{"name": "get_profile", "arguments": {"detail": "full"}}</tool_call>`,
		"```json\n{\"name\":\"get_profile\",\"parameters\":{\"detail\":\"full\"}}\n```",
		`[{"name":"get_profile","arguments":"{\"detail\":\"full\"}"}]`,
		`<think>нужно посмотреть профиль</think>{"type":"function","function":{"name":"get_profile","arguments":{"detail":"full"}}}`,
	}
	for _, c := range cases {
		llm := &mockLLM{responses: []openrouter.Message{
			{Role: "assistant", Content: c},
			{Role: "assistant", Content: "готово"},
		}}
		tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: "{}"}
		e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second}
		got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
		if err != nil || got != "готово" {
			t.Fatalf("%s: got %q, %v", c, got, err)
		}
		if len(tls.args) != 1 || tls.args[0] != `{"detail":"full"}` {
			t.Errorf("%s: вызов из текста не выполнен: %v", c, tls.args)
		}
	}
}

func TestRunPlainJSONStaysText(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Content: `Пример: {"name":"Вася"}`}}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil || got != `Пример: {"name":"Вася"}` {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestRunThinkStripped(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Content: "<think>рассуждаю</think>\nПривет!"}}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), &mockTools{}, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil || got != "Привет!" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestRunToolTimeout(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("c1", "get_profile", `{}`),
		{Role: "assistant", Content: "не дождался"},
	}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second, ToolTimeout: 20 * time.Millisecond}
	got, err := e.Run(context.Background(), slowTools{}, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil || got != "не дождался" {
		t.Fatalf("got %q, %v", got, err)
	}
	last := llm.requests[1].Messages[len(llm.requests[1].Messages)-1]
	if last.Content != "ошибка инструмента: сервис не ответил вовремя" {
		t.Errorf("результат тула = %q", last.Content)
	}
}

type slowTools struct{}

func (slowTools) Definitions(context.Context) []openrouter.Tool {
	return []openrouter.Tool{profileTool()}
}

func (slowTools) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, bool, error) {
	<-ctx.Done()
	return "", true, ctx.Err()
}

type scriptLLM struct {
	steps []func(openrouter.ChatRequest) (openrouter.Message, error)
	n     int
}

func (s *scriptLLM) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	if s.n >= len(s.steps) {
		return openrouter.Message{}, fmt.Errorf("script exhausted")
	}
	f := s.steps[s.n]
	s.n++
	return f(in)
}

func namedTool(name string) openrouter.Tool {
	return openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{Name: name}}
}

func TestRunLLMError(t *testing.T) {
	llm := &mockLLM{err: fmt.Errorf("openrouter 500")}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 3, StepTimeout: time.Second}
	_, err := e.Run(context.Background(), &mockTools{}, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err == nil {
		t.Fatal("ошибка LLM должна пробрасываться для фолбэка")
	}
}

func TestRunUnknownToolFedBack(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("call_1", "nonexistent_tool", `{}`),
		{Role: "assistant", Content: "ладно, без тула"},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}

	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "ладно, без тула" {
		t.Errorf("ответ = %q", got)
	}
	second := llm.requests[1]
	last := second.Messages[len(second.Messages)-1]
	if last.Role != "tool" || last.Content != "неизвестный инструмент: nonexistent_tool" {
		t.Errorf("LLM не получил сообщение о неизвестном туле: %+v", last)
	}
}

func TestRunToolErrorFedBack(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("call_1", "get_profile", `{}`),
		{Role: "assistant", Content: "не вышло, но живём"},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, err: fmt.Errorf("core недоступен")}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}

	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "не вышло, но живём" {
		t.Errorf("ответ = %q", got)
	}
	second := llm.requests[1]
	last := second.Messages[len(second.Messages)-1]
	if last.Role != "tool" || last.Content != "ошибка инструмента: core недоступен" {
		t.Errorf("ошибка тула не дошла до LLM: %+v", last)
	}
}

type flakyTools struct {
	mockTools
	failures int
}

func (f *flakyTools) Execute(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if len(f.executed) < f.failures {
		f.executed = append(f.executed, name)
		return "", true, context.DeadlineExceeded
	}
	return f.mockTools.Execute(ctx, name, args)
}

func TestAFailedCallIsTriedAgainAndASuccessfulOneIsNot(t *testing.T) {
	same := toolCallMsg("call", "get_profile", `{}`)
	llm := &mockLLM{responses: []openrouter.Message{same, same, same, {Role: "assistant", Content: "записал"}}}
	src := &flakyTools{mockTools: mockTools{defs: []openrouter.Tool{profileTool()}, result: "готово"}, failures: 1}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 6, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), src, []openrouter.Message{{Role: "user", Content: "запиши"}}, nil)
	if err != nil || got == "" {
		t.Fatalf("%q, %v", got, err)
	}
	if len(src.executed) != 2 {
		t.Fatalf("the tool ran %d times, want the failed call and one more", len(src.executed))
	}
	var results []string
	for _, m := range llm.requests[len(llm.requests)-1].Messages {
		if m.Role == "tool" {
			results = append(results, m.Content)
		}
	}
	if len(results) < 2 || !strings.Contains(results[0], "не ответил вовремя") || results[1] != "готово" {
		t.Fatalf("results %q", results)
	}
}

func TestACallThatKeepsFailingIsGivenUp(t *testing.T) {
	same := toolCallMsg("call", "get_profile", `{}`)
	llm := &mockLLM{responses: []openrouter.Message{same}}
	src := &flakyTools{mockTools: mockTools{defs: []openrouter.Tool{profileTool()}}, failures: 100}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 10, StepTimeout: time.Second}
	_, _ = e.Run(context.Background(), src, []openrouter.Message{{Role: "user", Content: "запиши"}}, nil)
	if len(src.executed) != toolTries {
		t.Fatalf("the tool ran %d times, want %d", len(src.executed), toolTries)
	}
}

func TestRunPassesToolDefinitions(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Content: "ок"}}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 2, StepTimeout: time.Second}
	if _, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "x"}}, nil); err != nil {
		t.Fatal(err)
	}
	if len(llm.requests[0].Tools) != 1 || llm.requests[0].Tools[0].Function.Name != "get_profile" {
		t.Errorf("дефиниции тулов не переданы: %+v", llm.requests[0].Tools)
	}
	if llm.requests[0].ToolChoice != "auto" {
		t.Errorf("tool_choice = %v", llm.requests[0].ToolChoice)
	}
}

func TestPlainError(t *testing.T) {
	cases := map[string]string{
		`ошибка инструмента: сервис pomodoro недоступен: Post "http://127.0.0.1:1/x": dial tcp`: "сервис pomodoro недоступен",
		`задачу «Йога» не нашёл`:      "задачу «Йога» не нашёл",
		`tasks 500: {"error":"boom"}`: "tasks 500:",
	}
	for in, want := range cases {
		if got := plainError(in); got != want {
			t.Errorf("plainError(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunAnswerInReasoning(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{{Role: "assistant", Reasoning: "User says hi.\n\nПривет! Чем помочь?"}}}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), &mockTools{defs: []openrouter.Tool{profileTool()}},
		[]openrouter.Message{{Role: "user", Content: "привет"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Привет! Чем помочь?" {
		t.Errorf("ответ = %q", got)
	}
}

func TestRunToolCallInReasoning(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		{Role: "assistant", Reasoning: `I need the profile. {"name":"get_profile","arguments":{}}`},
		{Role: "assistant", Reasoning: "Ответ: часовой пояс Europe/Moscow."},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: `{"timezone":"Europe/Moscow"}`}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	got, err := e.Run(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "таймзона?"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tls.executed) != 1 || tls.executed[0] != "get_profile" {
		t.Errorf("инструменты = %v", tls.executed)
	}
	if got != "часовой пояс Europe/Moscow." {
		t.Errorf("ответ = %q", got)
	}
}

func stepsOf(into *[]Step) Hooks {
	return Hooks{Step: func(s Step) { *into = append(*into, s) }}
}

func stepWith(steps []Step, title string) (Step, bool) {
	for _, s := range steps {
		if s.Title == title {
			return s, true
		}
	}
	return Step{}, false
}

func TestARepeatedCallAndTheClosingAnswerLeaveTheirOwnSteps(t *testing.T) {
	llm := &mockLLM{responses: []openrouter.Message{
		toolCallMsg("call_x", "get_profile", `{}`),
		toolCallMsg("call_y", "get_profile", `{}`),
		{Role: "assistant", Content: "таймзона Москва", Model: "vendor/model-b", Attempts: 2},
	}}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: "{}"}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	var steps []Step
	hooks := stepsOf(&steps)
	if _, err := e.RunHooked(context.Background(), tls, []openrouter.Message{{Role: "system", Content: "Ты бот."}, {Role: "user", Content: "зациклись"}}, hooks); err != nil {
		t.Fatal(err)
	}
	repeat, ok := stepWith(steps, repeatTitle)
	if !ok || repeat.Kind != StepLog || repeat.Output != repeatedCallNote || repeat.Summary != worklog.Tool("get_profile", "{}", "", "").Title {
		t.Errorf("the repeated call: %+v", repeat)
	}
	closing, ok := stepWith(steps, finalTitle)
	if !ok || closing.Summary != reasonRepeats {
		t.Errorf("the closing request: %+v", closing)
	}
	answer := steps[len(steps)-1]
	if answer.Kind != StepModel || answer.Model != "vendor/model-b" || answer.Attempts != 2 || answer.Output != "таймзона Москва" {
		t.Errorf("the answering model: %+v", answer)
	}
	for _, want := range []string{"Системная инструкция: 7 знаков", "Пользователь:\nзациклись", "Вызывает: " + repeat.Summary} {
		if !strings.Contains(answer.Input, want) {
			t.Errorf("the request lacks %q: %s", want, answer.Input)
		}
	}
}

func TestAnAnswerAssembledByCodeIsAStepOfItsOwn(t *testing.T) {
	failing := func(openrouter.ChatRequest) (openrouter.Message, error) {
		return openrouter.Message{}, fmt.Errorf("502")
	}
	llm := &scriptLLM{steps: []func(openrouter.ChatRequest) (openrouter.Message, error){
		func(openrouter.ChatRequest) (openrouter.Message, error) {
			return toolCallMsg("c1", "tasks_create_task", `{"title":"зал"}`), nil
		},
		failing, failing, failing,
	}}
	tls := &mockTools{defs: []openrouter.Tool{namedTool("tasks_create_task")}, result: `{"status":"создана"}`}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 5, StepTimeout: time.Second}
	var steps []Step
	got, err := e.RunHooked(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "добавь зал"}}, stepsOf(&steps))
	if err != nil || got != "Готово: создал задачу." {
		t.Fatalf("%q, %v", got, err)
	}
	assembled, ok := stepWith(steps, summaryTitle)
	if !ok || assembled.Kind != StepLog || assembled.Output != got {
		t.Errorf("the code answer: %+v", assembled)
	}
	failed := 0
	for _, s := range steps {
		if s.Kind == StepModel && s.Error == "502" {
			failed++
		}
	}
	if failed != 3 {
		t.Errorf("%d model steps carry the error, want 3", failed)
	}
}

func TestAHugeRequestIsCutAndMarked(t *testing.T) {
	req := openrouter.ChatRequest{Messages: []openrouter.Message{{Role: "system", Content: "Ты бот."}, {Role: "user", Content: "что со сном?"}}}
	for range 6 {
		req.Messages = append(req.Messages, openrouter.Message{Role: "tool", Content: strings.Repeat("я", 5000)})
	}
	step := ModelStep(req, openrouter.Message{Content: "ответ"}, nil, time.Now())
	if !step.Truncated || !strings.HasSuffix(step.Input, "…") || len([]rune(step.Input)) > inputLimit+messageLimit {
		t.Errorf("truncated %v, %d runes", step.Truncated, len([]rune(step.Input)))
	}
	small := ModelStep(openrouter.ChatRequest{Messages: []openrouter.Message{{Role: "user", Content: "привет"}}}, openrouter.Message{}, errors.New("502"), time.Now())
	if small.Truncated || small.Input != "Пользователь:\nпривет" || small.Error != "502" {
		t.Errorf("a small request: %+v", small)
	}
}

func TestASearchThatFindsNothingNewEndsWithAnAnswer(t *testing.T) {
	var asked []any
	step := func(i int) func(openrouter.ChatRequest) (openrouter.Message, error) {
		return func(in openrouter.ChatRequest) (openrouter.Message, error) {
			asked = append(asked, in.ToolChoice)
			if in.ToolChoice == choiceNone {
				return openrouter.Message{Role: "assistant", Content: "записей нет"}, nil
			}
			return toolCallMsg(fmt.Sprintf("c%d", i), "get_profile", fmt.Sprintf(`{"text":"слово %d"}`, i)), nil
		}
	}
	llm := &scriptLLM{}
	for i := range 8 {
		llm.steps = append(llm.steps, step(i))
	}
	tls := &mockTools{defs: []openrouter.Tool{profileTool()}, result: "Сообщений нет."}
	e := &Engine{LLM: llm, Model: "m", MaxIterations: 14, StepTimeout: time.Second}
	got, err := e.RunHooked(context.Background(), tls, []openrouter.Message{{Role: "user", Content: "найди"}}, Hooks{
		Gate: func(_ context.Context, draft string) (Ruling, error) { return Ruling{Pass: true, Text: draft}, nil },
	})
	if err != nil || got != "записей нет" || len(asked) != 4 {
		t.Errorf("answer %q, err %v, tool choices %v", got, err, asked)
	}
}
