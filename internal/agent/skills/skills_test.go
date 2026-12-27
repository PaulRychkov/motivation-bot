package skills

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	bot "github.com/PaulRychkov/motivation-bot"
)

func library(t *testing.T) *Library {
	t.Helper()
	lib, err := Load(fstest.MapFS{
		"sport.md":     {Data: []byte("---\nabout: спорт\n---\nПравила спорта")},
		"nutrition.md": {Data: []byte("---\nabout: питание\n---\nПравила питания")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestASkillIsReadByItsName(t *testing.T) {
	to := library(t).Tools()
	text, handled, err := to.Execute(context.Background(), OpenTool, json.RawMessage(`{"name":"Nutrition"}`))
	if err != nil || !handled || text != "Правила питания" {
		t.Fatalf("%q, %v, %v", text, handled, err)
	}
	if _, _, err := to.Execute(context.Background(), OpenTool, json.RawMessage(`{"name":"магия"}`)); err == nil || !strings.Contains(err.Error(), "sport — спорт") {
		t.Fatalf("an unknown skill: %v", err)
	}
}

func TestEverySkillOfTheBotIsReadable(t *testing.T) {
	lib, err := Load(bot.SkillsFS)
	if err != nil || len(lib.skills) == 0 {
		t.Fatalf("%d skills, %v", len(lib.skills), err)
	}
}
