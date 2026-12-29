package run

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	bot "github.com/PaulRychkov/motivation-bot"

	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
)

func TestTheSystemSkillCoversTheScreenTheAppsAndTheirFailures(t *testing.T) {
	library, err := skills.Load(bot.SkillsFS)
	if err != nil {
		t.Fatal(err)
	}
	catalog := library.Catalog()
	for _, want := range []string{"плашка поверх окон", "какие есть приложения", "на чём работает бот", "вылетает", "молчит телефон"} {
		if !strings.Contains(catalog, want) {
			t.Fatalf("the model cannot tell to open the skill for «%s»", want)
		}
	}
	text, _, err := library.Tools().Execute(context.Background(), skills.OpenTool, json.RawMessage(`{"name":"system"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Плашка отдыха", "Приложения и где что лежит", "Приложение вылетает", "get_phone_activity", "get_profile (own_messages)"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the skill says nothing of «%s»", want)
		}
	}
	if strings.Contains(text, "выключить нельзя") || strings.Contains(text, "Отдельного выключателя нет") {
		t.Fatal("every message of the bot can be switched off now")
	}
}
