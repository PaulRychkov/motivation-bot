package skills

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

type recorder struct {
	ran  []string
	defs []string
}

func (r *recorder) Definitions(context.Context) []openrouter.Tool {
	var out []openrouter.Tool
	for _, name := range r.defs {
		out = append(out, openrouter.Tool{Type: "function", Function: openrouter.ToolFunction{Name: name}})
	}
	return out
}

func (r *recorder) Execute(_ context.Context, name string, _ json.RawMessage) (string, bool, error) {
	r.ran = append(r.ran, name)
	return "{}", true, nil
}

func library(t *testing.T) *Library {
	t.Helper()
	lib, err := Load(fstest.MapFS{
		"sport.md":     {Data: []byte("---\nabout: спорт\ntools: ask_workout, sport_overview\n---\nПравила спорта")},
		"nutrition.md": {Data: []byte("---\nabout: питание\ntools: log_meal\n---\nПравила питания")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func names(defs []openrouter.Tool) string {
	var out []string
	for _, d := range defs {
		out = append(out, d.Function.Name)
	}
	return strings.Join(out, ",")
}

func TestNoSkillIsOpenUntilTheModelOpensIt(t *testing.T) {
	src := &recorder{defs: []string{"log_meal", "ask_workout"}}
	box := library(t).Box(src)
	if got := names(box.Definitions(context.Background())); got != OpenTool {
		t.Fatalf("before a choice the model must see only %s, got %s", OpenTool, got)
	}
	text, _, err := box.Execute(context.Background(), OpenTool, json.RawMessage(`{"name":"nutrition"}`))
	if err != nil || !strings.Contains(text, "Правила питания") {
		t.Fatalf("open: %q, %v", text, err)
	}
	if got := names(box.Definitions(context.Background())); got != "log_meal,"+OpenTool {
		t.Fatalf("only the chosen skill must open, got %s", got)
	}
}
