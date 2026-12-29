package run

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

func TestOnlyChangesOfHisDataNeedHisWords(t *testing.T) {
	done, asked := []string{}, 0
	box := tools.NewStatic()
	for _, name := range []string{"log_meal", "meals_of_day", "save_note", tools.ChoiceTool} {
		box.Add(name, "", nil, func(context.Context, json.RawMessage) (string, error) {
			done = append(done, name)
			return "ок", nil
		})
	}
	src := consulted{box, &gate.Consent{Ask: func(context.Context, string, openrouter.ChatRequest) (openrouter.Message, error) {
		asked++
		return openrouter.Message{Content: `{"allowed":false,"why":"он только спрашивает"}`}, nil
	}}}
	for _, name := range []string{"meals_of_day", "save_note", tools.ChoiceTool, "log_meal"} {
		_, handled, err := src.Execute(context.Background(), name, nil)
		if !handled || (err != nil) != (name == "log_meal") {
			t.Fatalf("%s: handled %v, %v", name, handled, err)
		}
	}
	if asked != 1 || len(done) != 3 {
		t.Fatalf("asked %d times, done %v", asked, done)
	}
}
