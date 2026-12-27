package react

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

type scripted struct {
	answers []openrouter.Message
	asked   []openrouter.ChatRequest
}

func (s *scripted) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	s.asked = append(s.asked, in)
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

func said(text string) openrouter.Message { return openrouter.Message{Content: text} }

func only(want string) func(context.Context, string) (Ruling, error) {
	return func(_ context.Context, draft string) (Ruling, error) {
		if draft == want {
			return Ruling{Pass: true, Text: draft}, nil
		}
		return Ruling{Note: "не то: " + draft, Reasons: []string{"нет «" + want + "»"}}, nil
	}
}

func looking(count *int) *tools.Static {
	src := tools.NewStatic()
	src.Add("look", "look", nil, func(context.Context, json.RawMessage) (string, error) { *count++; return "Сон с 02:41", nil })
	return src
}

func TestNothingLeavesWithoutThePassOfTheGate(t *testing.T) {
	const right = "Сон с 02:41."
	refusals := make([]openrouter.Message, 40)
	for i := range refusals {
		refusals[i] = said("Это невозможно.")
	}
	for name, tc := range map[string]struct {
		answers []openrouter.Message
		want    string
		checks  []string
		fails   bool
	}{
		"right at once":            {[]openrouter.Message{said(right)}, right, []string{passedSummary}, false},
		"held, then right":         {[]openrouter.Message{said("Не знаю."), call("look"), said(right)}, right, []string{heldSummary, passedSummary}, false},
		"held three times":         {[]openrouter.Message{said("1"), said("2"), said("3"), said(right)}, right, []string{heldSummary, heldSummary, heldSummary, passedSummary}, false},
		"never right":              {refusals, "", slices.Repeat([]string{heldSummary}, 5), true},
		"the model is gone":        {[]openrouter.Message{said("Не знаю.")}, "", []string{heldSummary}, true},
		"says it is ready already": {[]openrouter.Message{said("Не знаю."), said("ГОТОВО")}, "", []string{heldSummary, heldSummary}, true},
	} {
		looked := 0
		var checks []string
		got, err := (&Engine{LLM: &scripted{answers: tc.answers}}).RunHooked(context.Background(), looking(&looked), []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{
			Gate: only(right),
			Step: func(s Step) {
				if s.Kind == StepCheck {
					checks = append(checks, s.Summary)
				}
			},
		})
		if got != tc.want || (err != nil) != tc.fails || !slices.Equal(checks, tc.checks) {
			t.Errorf("%s: %q, %v, checks %q", name, got, err, checks)
		}
	}
}

func TestTheLastStepIsKeptForAnAnswer(t *testing.T) {
	const honest = "Не записал: в плане этого дня нет события."
	var answers []openrouter.Message
	for i := range 3 {
		answers = append(answers, openrouter.Message{ToolCalls: []openrouter.ToolCall{{Type: "function", Function: openrouter.ToolCallFunction{Name: "look", Arguments: `{"n":` + strconv.Itoa(i) + `}`}}}})
	}
	looked := 0
	llm := &scripted{answers: append(answers, said(honest))}
	got, err := (&Engine{LLM: llm, MaxIterations: 4}).RunHooked(context.Background(), looking(&looked), []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{Gate: only(honest)})
	if err != nil || got != honest || looked != 3 {
		t.Fatalf("%q, %v, looked %d", got, err, looked)
	}
	final := llm.asked[len(llm.asked)-1]
	if final.ToolChoice != choiceNone || final.Messages[len(final.Messages)-1].Content != closingNote {
		t.Errorf("the last step still lets the model call tools: %v, %q", final.ToolChoice, final.Messages[len(final.Messages)-1].Content)
	}
}

func TestARefusedLastAnswerIsWrittenOnceMore(t *testing.T) {
	const honest = "Кекс исправить не вышло: записано 600 г, должно быть 120."
	looked := 0
	llm := &scripted{answers: []openrouter.Message{call("look"), said("обещаю исправить"), said(honest)}}
	got, err := (&Engine{LLM: llm, MaxIterations: 2}).RunHooked(context.Background(), looking(&looked), []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{Gate: only(honest)})
	if err != nil || got != honest || llm.asked[2].ToolChoice != choiceNone {
		t.Fatalf("%q, %v, asked %d", got, err, len(llm.asked))
	}
}

func TestAnUnfulfilledTaskSaysWhatIsMissing(t *testing.T) {
	llm := &scripted{answers: slices.Repeat([]openrouter.Message{said("Это невозможно.")}, 8)}
	_, err := (&Engine{LLM: llm}).RunHooked(context.Background(), tools.NewStatic(), []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{Gate: only("1480")})
	var unfulfilled *Unfulfilled
	if !errors.As(err, &unfulfilled) || len(unfulfilled.Reasons) != 1 || unfulfilled.Reasons[0] != "нет «1480»" {
		t.Fatalf("%v", err)
	}
}

func TestARefusedAnswerStaysInFrontOfTheModel(t *testing.T) {
	looked := 0
	llm := &scripted{answers: []openrouter.Message{call("look"), said("Первый отказ."), said("Второй отказ."), said("Сон с 02:41.")}}
	if _, err := (&Engine{LLM: llm}).RunHooked(context.Background(), looking(&looked), []openrouter.Message{{Role: "user", Content: "Когда я лёг?"}}, Hooks{Gate: only("Сон с 02:41.")}); err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, m := range llm.asked[3].Messages {
		shown = append(shown, m.Content)
	}
	want := []string{"Когда я лёг?", "", "Сон с 02:41", "Первый отказ.", "не то: Первый отказ.", "Второй отказ.", "не то: Второй отказ."}
	if !slices.Equal(shown, want) {
		t.Errorf("%q", shown)
	}
}

func TestAfterAChangeTheDataIsReadAgain(t *testing.T) {
	looked := 0
	src := looking(&looked)
	src.Add("log_meal", "", nil, func(context.Context, json.RawMessage) (string, error) { return "записано", nil })
	llm := &scripted{answers: []openrouter.Message{call("look"), call("log_meal"), call("look"), call("log_meal"), said("Сон с 02:41.")}}
	if _, err := (&Engine{LLM: llm}).RunHooked(context.Background(), src, []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{Gate: only("Сон с 02:41.")}); err != nil || looked != 2 {
		t.Fatalf("%v, looked %d", err, looked)
	}
}

func TestANewMessageStopsTheAnswer(t *testing.T) {
	newer := false
	gate := func(context.Context, string) (Ruling, error) {
		newer = true
		return Ruling{Pass: true, Text: "Готово."}, nil
	}
	_, err := (&Engine{LLM: &scripted{answers: []openrouter.Message{said("Готово.")}}}).RunHooked(context.Background(), tools.NewStatic(), []openrouter.Message{{Role: "user", Content: "?"}},
		Hooks{Gate: gate, Stale: func() bool { return newer }})
	if !errors.Is(err, ErrStale) {
		t.Fatalf("%v", err)
	}
}

func TestRepeatedCallsAreFollowedByAnAnswer(t *testing.T) {
	looked := 0
	llm := &scripted{answers: []openrouter.Message{call("look"), call("look"), said("Сон с 02:41.")}}
	got, err := (&Engine{LLM: llm}).RunHooked(context.Background(), looking(&looked), []openrouter.Message{{Role: "user", Content: "?"}}, Hooks{Gate: only("Сон с 02:41.")})
	if err != nil || got != "Сон с 02:41." || looked != 1 || llm.asked[2].ToolChoice != choiceNone {
		t.Fatalf("%q %v looked %d choice %q", got, err, looked, llm.asked[2].ToolChoice)
	}
}
