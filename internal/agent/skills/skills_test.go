package skills

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

type recorder struct{ ran []string }

func (r *recorder) Definitions(context.Context) []openrouter.Tool { return nil }

func (r *recorder) Execute(_ context.Context, name string, _ json.RawMessage) (string, bool, error) {
	r.ran = append(r.ran, name)
	return "{}", true, nil
}

func library(t *testing.T) *Library {
	t.Helper()
	lib, err := Load(fstest.MapFS{
		"sport.md":     {Data: []byte("---\nabout: спорт\ntriggers: зал=, зале=, подход\ntools: ask_workout, sport_overview\nspoken: ask_workout\n---\nПравила спорта")},
		"nutrition.md": {Data: []byte("---\nabout: питание\ntriggers: ккал, еда\ntools: log_meal\n---\nПравила питания")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestAFormNeedsWordsAboutIt(t *testing.T) {
	lib := library(t)
	for name, tc := range map[string]struct {
		said string
		tool string
		runs bool
	}{
		"a stray number":             {"34", "ask_workout", false},
		"talk about food":            {"ккал многовато", "ask_workout", false},
		"a word that only begins so": {"залил хлопья молоком", "ask_workout", false},
		"talk about the gym":         {"был в зале", "ask_workout", true},
		"an overview needs no words": {"34", "sport_overview", true},
	} {
		src := &recorder{}
		box := lib.Box(src, lib.Match(tc.said), lib.Match(tc.said))
		_, handled, err := box.Execute(context.Background(), tc.tool, json.RawMessage(`{}`))
		if !handled || (err == nil) != tc.runs || (len(src.ran) == 1) != tc.runs {
			t.Errorf("%s: handled %v, error %v, ran %v", name, handled, err, src.ran)
		}
	}
}

func TestOpeningTheSkillDoesNotShowItsForm(t *testing.T) {
	src := &recorder{}
	box := library(t).Box(src, nil, nil)
	if text, _, err := box.Execute(context.Background(), OpenTool, json.RawMessage(`{"name":"sport"}`)); err != nil || !strings.Contains(text, "Правила спорта") {
		t.Fatalf("open: %q, %v", text, err)
	}
	if _, _, err := box.Execute(context.Background(), "ask_workout", json.RawMessage(`{}`)); err == nil || len(src.ran) != 0 {
		t.Fatalf("the form was shown without a word about it: %v", err)
	}
}
