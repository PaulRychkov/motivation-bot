package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	bot "github.com/PaulRychkov/motivation-bot"
)

func wellnessTools(t *testing.T, answers map[string]string) (*fakeService, *Static) {
	t.Helper()
	fake, srv := newFake(t, answers)
	zone := time.FixedZone("UTC+5", 5*3600)
	evening := func() time.Time { return time.Date(2026, 12, 14, 20, 0, 0, 0, zone) }
	return fake, NewWellness(srv.URL, evening, evening).Tools()
}

func used(t *testing.T, s *Static, name, args string) string {
	t.Helper()
	out, ok, err := s.Execute(context.Background(), name, json.RawMessage(args))
	if err != nil || !ok {
		t.Fatalf("%s: %v %v", name, ok, err)
	}
	return out
}

func contains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
}

const sportAnswer = `{"program":{"id":"p1","data":{"title":"Сплит","schedule":{"mode":"cycle","weekdays":[]},"days":[{"title":"Грудь","groups":[{"name":"Грудь","sets":6,"exercises":[{"name":"Жим лёжа"}]}]}]}},
	"next":{"date":"2026-12-15","title":"Грудь"},"week":[{"group":"Бицепс","sets":6,"planned":6}],"workouts":1,
	"last":[{"name":"Молотки","group":"Бицепс","date":"2026-12-14","sets":2,"weight":14,"reps":12}]}`

func TestSportOverviewNamesDatesTimesAndWeights(t *testing.T) {
	_, s := wellnessTools(t, map[string]string{
		"GET /api/v1/sport/summary": sportAnswer,
		"GET /api/v1/records/workout": `[{"id":"1a2b3c4d-0000-4000-8000-000000000000","date":"2026-12-14","data":{"title":"Бицепс","status":"confirmed","started_at":"2026-12-14T04:45:00Z","ended_at":"2026-12-14T05:21:00Z",
			"groups":[{"name":"Бицепс","sets":6,"exercises":[{"name":"Молотки","sets":2,"weight":14,"reps":12}]},{"name":"Квадрицепс","skipped":true}],"calories":210}}]`,
	})
	contains(t, used(t, s, "sport_overview", `{}`), "Грудь: Грудь 6 (Жим лёжа)", "Следующая: 15.12 (вт) — Грудь", "- 14.12: не по дням программы; сверх: Бицепс 6",
		"#1a2b3c4d 14.12 (пн) 09:45–10:21 Бицепс [записано]: Бицепс 6; Молотки 2 подх. 14 кг × 12. Не делал: Квадрицепс. 210 ккал", "Молотки (Бицепс): 14.12 (пн), 14 кг × 12, 2 подх.")
}

func TestSetProgramReplacesTheCurrentOne(t *testing.T) {
	fake, s := wellnessTools(t, map[string]string{"GET /api/v1/sport/summary": sportAnswer, "GET /api/v1/records/workout": `[]`, "PUT /api/v1/records/program/p1": `{"id":"p1"}`})
	used(t, s, "set_program", `{"title":"Верх и низ","days":[{"title":"Верх","groups":[{"name":"Грудь","sets":8}]}],"mode":"cycle"}`)
	data, _ := fake.last("PUT").Body["data"].(map[string]any)
	if data["title"] != "Верх и низ" || data["active"] != true || data["days"] == nil {
		t.Errorf("program %+v", data)
	}
}

func TestNutritionOverview(t *testing.T) {
	fake, s := wellnessTools(t, map[string]string{
		"GET /api/v1/nutrition/overview": `{"from":"2026-12-08","to":"2026-12-14","logged_days":2,"targets":{"values":{"kcal":2000,"protein":150},"deficit":400},"score":61,
			"nutrients":[{"key":"salt","title":"Соль","unit":"г","average":7.5,"target":5,"status":"high","known":0.95},{"key":"iodine","title":"Йод","unit":"мкг","average":10,"target":150,"status":"","known":0.1}],
			"findings":[{"text":"Соль: в среднем 7.5 г"}]}`,
		"GET /api/v1/records/meal":     `[{"id":"9f8e7d6c-0000-4000-8000-000000000000","date":"2026-12-14","at":"2026-12-14T08:05:00Z","data":{"title":"Гречка с курицей","items":[{"name":"Гречка","grams":200}],"total":{"kcal":432,"protein":53}}}]`,
		"GET /api/v1/nutrition/dishes": `[{"title":"Пельмени","total":{"kcal":700}}]`,
	})
	contains(t, used(t, s, "nutrition_overview", `{"order":"worst"}`), "дней с записями: 2 из 7", "Дефицит 400 ккал", "Соль: 7,5 г (5), много", "известно только для 10% еды",
		"#9f8e7d6c 14.12 (пн) 13:05 Гречка с курицей (Гречка 200 г): 432 ккал, белок 53 г", "Пельмени: 700 ккал")
	if q := fake.calls[0].Query; q != "from=2026-12-08&to=2026-12-14" {
		t.Errorf("query %s", q)
	}
}

func TestGoalKeepsItsLog(t *testing.T) {
	const id = "5a5b5c5d-0000-4000-8000-000000000000"
	fake, s := wellnessTools(t, map[string]string{
		"GET /api/v1/goals":              `[{"id":"` + id + `","data":{"title":"Снизить жир","status":"active","target":15,"log":[{"at":"2026-12-01T05:00:00Z","text":"Старт"}]},"goal":{"title":"Снизить жир","status":"active"}}]`,
		"PUT /api/v1/records/goal/" + id: `{"id":"` + id + `","data":{"title":"Снизить жир","status":"active","target":12,"log":[{"at":"2026-12-14T15:00:00Z","text":"Новая планка"}]}}`,
	})
	contains(t, used(t, s, "save_goal", `{"goal":"#5a5b5c5d","target":12,"note":"Новая планка"}`), "#5a5b5c5d Снизить жир: нужно 12", "14.12: Новая планка")
	data, _ := fake.last("PUT").Body["data"].(map[string]any)
	if list, _ := data["log"].([]any); len(list) != 2 || data["target"] != 12.0 || data["title"] != "Снизить жир" {
		t.Errorf("goal %+v", data)
	}
	if _, _, err := s.Execute(context.Background(), "save_goal", json.RawMessage(`{"goal":"#ffffffff","note":"х"}`)); err == nil {
		t.Error("a goal that does not exist was saved")
	}
}

func TestKnowledgeAnswersByTopicWithSources(t *testing.T) {
	k, err := LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		t.Fatal(err)
	}
	for question, want := range map[string]string{
		"сколько белка есть в дефиците":       "Сколько белка в день",
		"какой держать дефицит калорий":       "Какой дефицит калорий держать",
		"можно ли пить кофе вечером":          "Кофеин: доза и сон",
		"креатин и вода":                      "Креатин и вода",
		"сколько подходов на группу в неделю": "Сколько подходов в неделю на группу",
		"зачем флавоноиды":                    "Флавоноиды",
		"как сон влияет на сушку":             "Сон во время снижения веса",
	} {
		found := k.Find(question)
		if len(found) == 0 || !strings.Contains(strings.SplitN(found[0], "\n", 2)[0], want) {
			t.Errorf("%q gave %.120q, want %q first", question, found, want)
		}
	}
	if found := k.Find("погода в париже"); len(found) != 0 {
		t.Errorf("nonsense found %.80q", found[0])
	}
}

func TestResearchReadsPubMed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/esearch.fcgi" && strings.Contains(r.URL.Query().Get("term"), "[pt]"):
			_, _ = w.Write([]byte(`{"esearchresult":{"idlist":["28698222"]}}`))
		case r.URL.Path == "/efetch.fcgi":
			_, _ = w.Write([]byte(`<PubmedArticleSet><PubmedArticle><MedlineCitation><PMID>28698222</PMID><Article><Journal><JournalIssue><PubDate><Year>2018</Year></PubDate></JournalIssue></Journal>
				<ArticleTitle>Protein <i>and</i> muscle</ArticleTitle><Abstract><AbstractText Label="RESULTS">Gains stop at 1.62&#xa0;g/kg, p&lt;0.05.</AbstractText></Abstract></Article><MedlineJournalInfo><MedlineTA>Br J Sports Med</MedlineTA></MedlineJournalInfo></MedlineCitation></PubmedArticle></PubmedArticleSet>`))
		}
	}))
	t.Cleanup(srv.Close)
	out, err := NewResearch(srv.URL).Find(context.Background(), "protein muscle gain")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "Protein and muscle (Br J Sports Med, 2018) https://pubmed.ncbi.nlm.nih.gov/28698222/", "p<0.05")
	if _, err := NewResearch(srv.URL).Find(context.Background(), "белок"); err == nil {
		t.Error("a Russian query went to PubMed")
	}
}

func TestAPartDayIsShownAndKeptOutOfTheAverage(t *testing.T) {
	_, s := wellnessTools(t, map[string]string{
		"GET /api/v1/nutrition/overview": `{"from":"2026-12-12","to":"2026-12-14","logged_days":1,"targets":{"values":{"kcal":2000}},
			"days":[{"date":"2026-12-12","total":{"kcal":1900}},{"date":"2026-12-13","total":{"kcal":500},"partial":true},{"date":"2026-12-14","total":{"kcal":900},"partial":true}],
			"nutrients":[{"key":"kcal","title":"Калории","unit":"ккал","average":1900,"target":2000,"status":"ok","known":1}]}`,
		"GET /api/v1/records/meal": `[]`,
	})
	contains(t, used(t, s, "nutrition_overview", `{"days":3}`), "дней с записями: 3 из 3", "Неполные дни в средние ниже уже не вошли, поправку на них делать не надо: 13.12 (вс) — 500 ккал, записано мало; 14.12 (пн) — 900 ккал, день ещё идёт", "В среднем за полный день")
}
