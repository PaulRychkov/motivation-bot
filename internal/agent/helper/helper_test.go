package helper

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

type scripted struct {
	answers []openrouter.Message
	asked   []openrouter.ChatRequest
	err     error
}

func (s *scripted) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	s.asked = append(s.asked, in)
	if s.err != nil || len(s.answers) == 0 {
		return openrouter.Message{}, cmpError(s.err)
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	next.Role = "assistant"
	return next, nil
}

func cmpError(err error) error {
	if err != nil {
		return err
	}
	return context.DeadlineExceeded
}

func calls(name, args string) openrouter.Message {
	return openrouter.Message{ToolCalls: []openrouter.ToolCall{{Type: "function", Function: openrouter.ToolCallFunction{Name: name, Arguments: args}}}}
}

func says(text string) openrouter.Message { return openrouter.Message{Content: text} }

func books(written *int) tools.Source {
	s := tools.NewStatic()
	s.Add("get_journal", "журнал", nil, func(context.Context, json.RawMessage) (string, error) { return "- 09:45 зал", nil })
	s.Add("tasks_create_task", "создать", nil, func(context.Context, json.RawMessage) (string, error) {
		*written++
		return "создано", nil
	})
	return s
}

func stand(written *int, answers ...openrouter.Message) (*Helper, *scripted) {
	llm := &scripted{answers: answers}
	return &Helper{
		Config: Config{Model: "small", Vision: "eyes", Steps: 4, Timeout: 30 * time.Second, MaxTokens: 100, TokenBudget: 1000, Calls: 2},
		LLM:    llm, Prompt: "помощник", Read: books(written),
		Now: func() time.Time { return time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC) },
	}, llm
}

func offered(in openrouter.ChatRequest) []string {
	var out []string
	for _, d := range in.Tools {
		out = append(out, d.Function.Name)
	}
	return out
}

func TestTheHelperReadsAndAnswersInItsOwnShape(t *testing.T) {
	written := 0
	h, llm := stand(&written, calls("get_journal", `{}`), says("```json\n{\"answer\":\"зал был в 09:45\",\"facts\":[\"14.12 09:45 зал\"],\"missing\":\"\"}\n```"))
	got := h.Run(context.Background(), "когда был зал", false)
	if got.Status != Done || got.Answer != "зал был в 09:45" || len(got.Facts) != 1 {
		t.Fatalf("%+v", got)
	}
	first := llm.asked[0]
	if first.Model != "small" || first.MaxTokens != 100 || !slices.Equal(offered(first), []string{"get_journal"}) {
		t.Errorf("model %q, cap %d, tools %v", first.Model, first.MaxTokens, offered(first))
	}
	if system := first.Messages[0].Content; !strings.HasPrefix(system, "помощник") || !strings.Contains(system, "2026-12-14 11:00") {
		t.Errorf("system %q", system)
	}
	if len(first.Messages) != 2 || first.Messages[1].Content != "когда был зал" {
		t.Errorf("the helper gets the task only: %+v", first.Messages)
	}
}

func TestTheHelperCannotWrite(t *testing.T) {
	written := 0
	h, llm := stand(&written, calls("tasks_create_task", `{"title":"x"}`), says(`{"answer":"не могу","facts":[],"missing":""}`))
	h.Run(context.Background(), "создай задачу", false)
	if written != 0 {
		t.Fatal("the helper wrote")
	}
	if last := llm.asked[1].Messages; !strings.Contains(last[len(last)-1].Content, "неизвестный инструмент") {
		t.Errorf("%+v", last[len(last)-1])
	}
	for _, name := range readable {
		if tools.ActionLabel(name) != "" {
			t.Errorf("%s changes data and must not be given to the helper", name)
		}
	}
}

func TestAnAnswerOfTheHelperIsReadAsItComes(t *testing.T) {
	for text, want := range map[string]Report{
		`{"answer":"","facts":[],"missing":"записей за 3 декабря нет"}`: {Status: Nothing, Missing: "записей за 3 декабря нет"},
		"за день два помидора":                                          {Status: Done, Answer: "за день два помидора"},
		"{не json}":                                                     {Status: Done, Answer: "{не json}"},
	} {
		if got := parse(text); got.Status != want.Status || got.Answer != want.Answer || got.Missing != want.Missing {
			t.Errorf("%q: %+v", text, got)
		}
	}
	if got := parse("  "); got.Status != Failed || got.Answer != takeOver {
		t.Errorf("an empty answer: %+v", got)
	}
}

func TestAFailedHelperHandsTheWorkBack(t *testing.T) {
	written := 0
	h, llm := stand(&written)
	llm.err = &openrouter.HTTPError{Status: 429, Body: "rate limit"}
	got := h.Run(context.Background(), "a", false)
	if got.Status != Failed || got.Answer != takeOver || !strings.Contains(got.Missing, "Превышен лимит запросов к модели") {
		t.Fatalf("%+v", got)
	}

	h, llm = stand(&written, calls("get_journal", `{}`))
	if got = h.Run(context.Background(), "a", false); got.Status != Failed || !strings.Contains(got.Missing, "Модель не ответила вовремя") {
		t.Fatalf("a helper that stops answering after its tools: %+v", got)
	}
}

func TestTheHelperHasLimits(t *testing.T) {
	written := 0
	h, llm := stand(&written, says("раз"), says("два"), says("три"))
	h.Run(context.Background(), "1", false)
	h.Run(context.Background(), "2", false)
	if got := h.Run(context.Background(), "3", false); got.Status != Failed || len(llm.asked) != 2 {
		t.Errorf("third task of two allowed: %+v, %d calls", got, len(llm.asked))
	}

	h, llm = stand(&written, says("раз"))
	late, stop := context.WithTimeout(context.Background(), mainReserve+leastTime/2)
	defer stop()
	if got := h.Run(late, "a", false); got.Status != Failed || len(llm.asked) != 0 {
		t.Errorf("no time is left for the main model: %+v", got)
	}

	heavy := calls("get_journal", `{}`)
	heavy.Usage = openrouter.Usage{PromptTokens: 2000}
	h, llm = stand(&written, heavy, says("готово"))
	h.Run(context.Background(), "a", false)
	if len(llm.asked) != 2 || llm.asked[0].ToolChoice != "auto" || llm.asked[1].ToolChoice != "none" {
		t.Errorf("a spent budget closes the tools: %d calls", len(llm.asked))
	}
}

func TestPhotosGoToTheModelThatSees(t *testing.T) {
	written := 0
	h, llm := stand(&written, says(`{"answer":"чек на 320","facts":[],"missing":""}`))
	h.Photos = func(context.Context) ([]string, error) { return []string{"data:image/jpeg;base64,AA"}, nil }
	if got := h.Run(context.Background(), "что на фото", true); got.Status != Done {
		t.Fatalf("%+v", got)
	}
	if llm.asked[0].Model != "eyes" || len(llm.asked[0].Messages[1].Images) != 1 {
		t.Errorf("model %q, %+v", llm.asked[0].Model, llm.asked[0].Messages[1])
	}
	h, llm = stand(&written)
	if got := h.Run(context.Background(), "что на фото", true); got.Status != Failed || len(llm.asked) != 0 {
		t.Errorf("there is no photo: %+v", got)
	}
}

func TestTheToolChecksItsArguments(t *testing.T) {
	written := 0
	h, llm := stand(&written, says("ок"))
	source := h.Source()
	if _, handled, err := source.Execute(context.Background(), Tool, json.RawMessage(`{"task":"  "}`)); !handled || err == nil || len(llm.asked) != 0 {
		t.Errorf("an empty task: %v %v", handled, err)
	}
	out, _, err := source.Execute(context.Background(), Tool, json.RawMessage(`{"task":"свести"}`))
	if err != nil || out != `{"status":"ok","answer":"ок"}` {
		t.Errorf("%q %v", out, err)
	}
}
