package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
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
		gain   = "Сколько калорий сверху и с какой скоростью набирать"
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
		"как набрать мышечную массу":         {gain},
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

func TestResearchShowsTheConclusionWholeAndMarksWhatIsCut(t *testing.T) {
	long := strings.Repeat("background words ", 90)
	verdict := "Authors conclude " + strings.Repeat("carefully ", 120) + "that nothing else was tested."
	article := func(id, abstract string) string {
		return `<PubmedArticle><MedlineCitation><PMID>` + id + `</PMID><Article><ArticleTitle>T` + id + `</ArticleTitle><Abstract>` + abstract + `</Abstract></Article></MedlineCitation></PubmedArticle>`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/esearch.fcgi" {
			_, _ = w.Write([]byte(`{"esearchresult":{"idlist":["1","2","3"]}}`))
			return
		}
		_, _ = w.Write([]byte(`<PubmedArticleSet>` +
			article("1", `<AbstractText Label="BACKGROUND" NlmCategory="BACKGROUND">`+long+`</AbstractText><AbstractText Label="INTERPRETATION" NlmCategory="CONCLUSIONS">`+verdict+`</AbstractText>`) +
			article("2", `<AbstractText>Opening sentence. `+long+`Final sentence.</AbstractText>`) +
			article("3", ``) +
			`</PubmedArticleSet>`))
	}))
	t.Cleanup(srv.Close)
	out, err := NewResearch(srv.URL).Find(context.Background(), "sleep and strength")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Вывод авторов: "+verdict+"\n  Остальная аннотация: [начало обрезано] …",
		"Вывод авторов отдельно не выделен. Аннотация: [начало обрезано] …", "Final sentence.", "T3 (, ) https://pubmed.ncbi.nlm.nih.gov/3/\n  Аннотации нет.")
	if strings.Contains(out, "Opening sentence") {
		t.Errorf("the beginning of a long abstract was not cut: %s", out)
	}
}

func TestResearchDropsTheLastWordsUntilSomethingIsFound(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/esearch.fcgi" {
			_, _ = w.Write([]byte(`<PubmedArticleSet><PubmedArticle><MedlineCitation><PMID>7</PMID></MedlineCitation></PubmedArticle></PubmedArticleSet>`))
			return
		}
		term, _, _ := strings.Cut(r.URL.Query().Get("term"), " AND ")
		asked = append(asked, term)
		if term == "energy surplus lean mass" {
			_, _ = w.Write([]byte(`{"esearchresult":{"idlist":["7"]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"esearchresult":{"idlist":[]}}`))
	}))
	t.Cleanup(srv.Close)
	research := NewResearch(srv.URL)
	out, err := research.Find(context.Background(), "energy surplus lean mass gain rate")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "по словам «energy surplus lean mass»", "https://pubmed.ncbi.nlm.nih.gov/7/")
	asked = nil
	if out, err = research.Find(context.Background(), "sleep loss strength output men"); err != nil || strings.Contains(out, "https://") {
		t.Fatalf("found %q, %v", out, err)
	}
	if last := asked[len(asked)-1]; last != "sleep loss strength" {
		t.Errorf("stopped at %q, the topic must keep at least half of the words", last)
	}
}
