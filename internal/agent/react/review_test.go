package react

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

type scripted struct {
	answers []openrouter.Message
	asked   [][]openrouter.Message
}

func (s *scripted) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	s.asked = append(s.asked, in.Messages)
	if len(s.answers) == 0 {
		return openrouter.Message{}, context.DeadlineExceeded
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	next.Role = "assistant"
	return next, nil
}

func call(name string) openrouter.Message {
	return openrouter.Message{ToolCalls: []openrouter.ToolCall{{Type: "function", Function: openrouter.ToolCallFunction{Name: name, Arguments: "{}"}}}}
}

func TestTheAnswerIsCheckedOnceBeforeItIsSent(t *testing.T) {
	for name, tc := range map[string]struct {
		answers []openrouter.Message
		want    string
		tools   int
	}{
		"approved as it is":           {[]openrouter.Message{{Content: "Записал обед."}, {Content: "**Готово.**"}}, "Записал обед.", 0},
		"rewritten":                   {[]openrouter.Message{{Content: "Во сколько был зал?"}, {Content: "Зал был с 09:45 до 10:21."}}, "Зал был с 09:45 до 10:21.", 0},
		"approved and repeated":       {[]openrouter.Message{{Content: "Записал обед."}, {Content: "ГОТОВО\nЗаписал обед на 14:00."}}, "Записал обед на 14:00.", 0},
		"talks about the check":       {[]openrouter.Message{{Content: "Записал обед."}, {Content: "Черновик верный, можно отправлять."}}, "Записал обед.", 0},
		"searched and answered":       {[]openrouter.Message{{Content: "Не знаю."}, call("look"), {Content: "Сон с 02:41."}}, "Сон с 02:41.", 1},
		"the draft survives a outage": {[]openrouter.Message{{Content: "Черновик."}}, "Черновик.", 0},
	} {
		llm := &scripted{answers: tc.answers}
		looked, checks, steps := 0, 0, 0
		src := tools.NewStatic()
		src.Add("look", "look", nil, func(context.Context, json.RawMessage) (string, error) { looked++; return "данные", nil })
		e := &Engine{LLM: llm}
		got, err := e.RunHooked(context.Background(), src, []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{
			Step:   func(Step) { steps++ },
			Review: func(string, []string) string { checks++; return "проверь" },
		})
		if err != nil || got != tc.want || checks != 1 || looked != tc.tools || steps == 0 {
			t.Errorf("%s: %q, %v, checks %d, tools %d, steps %d", name, got, err, checks, looked, steps)
		}
	}
}
