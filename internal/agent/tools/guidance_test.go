package tools

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	bot "github.com/PaulRychkov/motivation-bot"
)

func TestToolsAndSkillsSayWhatToCallNext(t *testing.T) {
	k, err := LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		t.Fatal(err)
	}
	_, wellness := wellnessTools(t, nil)
	described := map[string]string{}
	for _, set := range []*Static{wellness, k.Tools(nil)} {
		for _, d := range set.Definitions(context.Background()) {
			described[d.Function.Name] = d.Function.Description
		}
	}
	for _, skill := range []string{"sport.md", "goals.md"} {
		raw, err := fs.ReadFile(bot.SkillsFS, skill)
		if err != nil {
			t.Fatal(err)
		}
		described[skill] = string(raw)
	}
	for place, next := range map[string][]string{
		"sport_overview": {"о весах и упражнениях"},
		"sleep_overview": {"health_knowledge"},
		"body_overview":  {"sleep_overview", "sport_overview"},
		"list_goals":     {"save_goal"},
		"sport.md":       {"as_last", "sleep_overview", "health_knowledge"},
		"goals.md":       {"sleep_overview", "list_goals"},
	} {
		for _, name := range next {
			if !strings.Contains(described[place], name) {
				t.Errorf("%s does not lead to %s: %s", place, name, described[place])
			}
		}
	}
}
