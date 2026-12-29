package tools

import (
	"slices"
	"strings"
	"testing"

	bot "github.com/PaulRychkov/motivation-bot"
)

func headings(found []string) []string {
	var out []string
	for _, section := range found {
		head, _, _ := strings.Cut(section, "\n")
		_, title, _ := strings.Cut(head, ". ")
		out = append(out, title)
	}
	return out
}

func TestKnowledgeAnswersOnlyWithSectionsOfTheTopic(t *testing.T) {
	k, err := LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		t.Fatal(err)
	}
	const (
		amount = "Сколько спать"
		stages = "Глубокий и быстрый сон: сколько бывает"
		night  = "Тренировка после короткой ночи"
		cut    = "Сон во время снижения веса"
		lift   = "Прогресс в силовых: какой вес брать и когда отказ опасен"
		near   = "До отказа или с запасом"
	)
	for question, want := range map[string][]string{
		"сколько нужно спать":                {amount},
		"мало ли глубокого сна":              {stages, cut, amount},
		"не выспался, идти ли на тренировку": {night, cut, amount},
		"как принимать мелатонин перед сном": {"Мелатонин"},
		"болит плечо при жиме лёжа":          {"Боль в плече и жим"},
		"можно ли совмещать бег и силовые":   {"Бег и силовые вместе"},
		"алкоголь после тренировки":          {"Алкоголь и тренировка"},
		"пропустил тренировку":               {"Пропущенные тренировки и перерыв"},
		"ибупрофен после тренировки":         {"Обезболивающие и мышцы"},
		"разминка перед жимом":               {"Разминка"},
		"какой вес брать от максимума":       {lift},
		"сколько отдыхать между подходами":   {"Отдых между подходами"},
		"когда отказ опасен":                 {lift, near},
		"что приготовить на ужин":            nil,
		"как прокачать навык публичной речи": nil,
	} {
		got := headings(k.Find(question))
		if len(got) == 0 && len(want) == 0 {
			continue
		}
		if len(got) == 0 || got[0] != want[0] || slices.ContainsFunc(got, func(title string) bool { return !slices.Contains(want, title) }) {
			t.Errorf("%q gave %q, want %q first and nothing outside %q", question, got, want, want)
		}
	}
}
