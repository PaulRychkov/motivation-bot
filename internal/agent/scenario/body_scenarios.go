package scenario

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var recordKinds = []string{"program", "workout", "meal", "body", "goal"}

const programForTests = "5c0d2f0e-0000-4000-8000-000000000001"

func (e *Env) resetRecords(ctx context.Context) error {
	for _, kind := range recordKinds {
		rows, err := e.Records(ctx, kind)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := e.Do(ctx, http.MethodDelete, e.Tasks+"/api/v1/records/"+kind+"/"+Str(r["id"]), nil, nil); err != nil {
				return err
			}
		}
	}
	day := func(title string, groups ...any) Obj {
		list := []Obj{}
		for i := 0; i < len(groups); i += 2 {
			list = append(list, Obj{"name": groups[i], "sets": groups[i+1]})
		}
		return Obj{"title": title, "groups": list}
	}
	if err := e.Do(ctx, http.MethodPut, e.Tasks+"/api/v1/records/program/"+programForTests, Obj{"data": Obj{
		"title": "Сплит на два дня", "type": "strength", "active": true, "schedule": Obj{"mode": "cycle", "weekdays": []int{}},
		"days": []Obj{day("Бицепс, квадрицепс, задние дельты", "Бицепс", 6, "Квадрицепс", 6, "Задние дельты", 3), day("Грудь, бицепс бедра", "Грудь", 6, "Бицепс бедра", 4)},
	}}, nil); err != nil {
		return err
	}
	return e.Do(ctx, http.MethodPost, e.Tasks+"/api/v1/records/body", Obj{"date": e.Today(), "data": Obj{"weight": 80, "fat": 18}}, nil)
}

func (e *Env) Records(ctx context.Context, kind string) ([]Obj, error) {
	var out []Obj
	err := e.Do(ctx, http.MethodGet, e.Tasks+"/api/v1/records/"+kind, nil, &out)
	return out, err
}

func recordCheck(kind string, f func(data Obj, s *Stack, t Turn) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, t Turn) error {
		rows, err := s.Records(ctx, kind)
		if err != nil {
			return err
		}
		if kind == "body" && len(rows) > 1 {
			rows = rows[:1]
		}
		if len(rows) != 1 {
			return fmt.Errorf("записей %s: %d, нужна одна", kind, len(rows))
		}
		data, _ := rows[0]["data"].(map[string]any)
		return f(data, s, t)
	}
}

func listed(data Obj, key string) []Obj {
	raw, _ := data[key].([]any)
	out := []Obj{}
	for _, v := range raw {
		if o, ok := v.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

func noneOf(kind string) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		rows, err := s.Records(ctx, kind)
		if err == nil && len(rows) > 0 {
			err = fmt.Errorf("лишняя запись %s", kind)
		}
		return err
	}
}

func every(checks ...func(context.Context, *Stack, Turn) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, t Turn) error {
		errs := make([]error, 0, len(checks))
		for _, c := range checks {
			errs = append(errs, c(ctx, s, t))
		}
		return all(errs...)
	}
}

func oneForm(_ context.Context, _ *Stack, t Turn) error {
	if n := strings.Count(t.Reply, "<b>"); n != 1 {
		return fmt.Errorf("форм в ответе %d, нужна одна без лишних слов", n)
	}
	if !strings.HasPrefix(t.Reply, "<b>") || strings.Contains(t.Reply, "ГОТОВО") {
		return fmt.Errorf("рядом с формой лишний текст")
	}
	return nil
}

func done(string, []string) string { return "ГОТОВО" }

func postedHas(parts ...string) func(context.Context, *Stack, Turn) error {
	return func(_ context.Context, _ *Stack, t Turn) error {
		for _, p := range parts {
			if !strings.Contains(strings.ToLower(t.Posted), strings.ToLower(p)) {
				return fmt.Errorf("под словами Павла нет «%s»: %s", p, oneLine(t.Posted, 300))
			}
		}
		return nil
	}
}

func programKept(ctx context.Context, s *Stack, _ Turn) error {
	return recordCheck("program", func(data Obj, _ *Stack, _ Turn) error {
		days := listed(data, "days")
		if len(days) != 2 || days[0]["title"] != "Бицепс, квадрицепс, задние дельты" || days[1]["title"] != "Грудь, бицепс бедра" {
			return fmt.Errorf("программу переписали без просьбы: %v", days)
		}
		return nil
	})(ctx, s, Turn{})
}

func workoutAfterwards() Scenario {
	ended := halfAnHourAgo()
	started := ended.Add(-48 * time.Minute)
	yesterday := ended.AddDate(0, 0, -1)
	logged := fmt.Sprintf(`{"started":"%s","ended":"%s","groups":[{"name":"Грудь","sets":3}]}`, started.Format("15:04"), ended.Format("15:04"))
	return Scenario{Name: "тренировка: пояснение и вчерашняя", Turns: []TurnSpec{
		{
			Say:         fmt.Sprintf("был в зале с %s до %s, грудь 3 подхода", started.Format("15:04"), ended.Format("15:04")),
			Ideal:       [][]IdealCall{C("log_workout", logged)},
			IdealAnswer: done,
			Check: every(oneForm, recordCheck("workout", func(data Obj, _ *Stack, t Turn) error {
				if strings.Contains(t.Reply, "Квадрицепс") {
					return fmt.Errorf("в форме день программы, который не делал: %s", oneLine(t.Reply, 200))
				}
				return eq("день программы", data["program_day"], 1.0)
			})),
		},
		{
			Say: "тренировки сместились из-за пропусков во вторник и четверг, сегодня была грудь",
			IdealAnswer: func(string, []string) string {
				return "Понял: из-за пропусков круг сдвинулся, сегодня была грудь, так и записано."
			},
			Check: every(programKept, recordCheck("workout", func(data Obj, _ *Stack, _ Turn) error {
				return all(eq("первая группа", listed(data, "groups")[0]["name"], "Грудь"), eq("день программы", data["program_day"], 1.0))
			})),
		},
		{
			Say:         "ты не спросил, что я делал вчера",
			Ideal:       [][]IdealCall{C("ask_workout", fmt.Sprintf(`{"date":"%s"}`, yesterday.Format("2006-01-02")))},
			IdealAnswer: done,
			Check:       postedHas("Тренировка " + yesterday.Format("02.01")),
		},
	}}
}

func bodyScenarios() []Scenario {
	ended := halfAnHourAgo()
	from, to := ended.Add(-36*time.Minute).Format("15:04"), ended.Format("15:04")
	return []Scenario{
		workoutAfterwards(),
		{Name: "тренировка словами", Turns: []TurnSpec{{
			Say:         fmt.Sprintf("был в зале с %s до %s, бицепс 6 подходов, квадры 6, задние дельты пропустил. молотки 3 подхода по 14 кг на 12", from, to),
			Ideal:       [][]IdealCall{C("log_workout", fmt.Sprintf(`{"started":"%s","ended":"%s","groups":[{"name":"Бицепс","sets":6,"exercises":[{"name":"Молотки","sets":3,"weight":14,"reps":12}]},{"name":"Квадрицепс","sets":6}]}`, from, to))},
			IdealAnswer: done,
			Check: every(oneForm, recordCheck("workout", func(data Obj, _ *Stack, _ Turn) error {
				groups := listed(data, "groups")
				if len(groups) < 3 {
					return fmt.Errorf("групп %d, нужно три с пропущенной", len(groups))
				}
				hammer := listed(groups[0], "exercises")
				if len(hammer) == 0 {
					return fmt.Errorf("упражнение не записано: %v", groups[0])
				}
				return all(eq("первая группа", groups[0]["name"], "Бицепс"), eq("подходы", groups[0]["sets"], 6.0), eq("вторая группа", groups[1]["name"], "Квадрицепс"),
					eq("пропущена", groups[2]["skipped"], true), eq("вес", hammer[0]["weight"], 14.0), eq("повторы", hammer[0]["reps"], 12.0))
			})),
		}}},
		{Name: "просто потренировался", Turns: []TurnSpec{{
			Say:         "я сегодня позанимался в зале",
			Ideal:       [][]IdealCall{C("ask_workout", `{}`)},
			IdealAnswer: done,
			Check:       every(oneForm, replyHas("Отметь группы"), noneOf("workout")),
		}}},
		{Name: "еда словами", Turns: []TurnSpec{{
			Say:         "пообедал: гречка 200 г, куриная грудка 150 и огурец",
			Ideal:       [][]IdealCall{C("log_meal", `{"title":"Гречка с курицей","kind":"lunch","items":[{"name":"гречка","english":"buckwheat groats, cooked","amount":"200 г","group":"whole_grains"},{"name":"куриная грудка","english":"chicken breast, baked","amount":"150","group":"poultry"},{"name":"огурец","english":"cucumber, raw","amount":"","group":"vegetables_other"}]}`)},
			IdealAnswer: done,
			Check: every(oneForm, replyHas("Итого"), recordCheck("meal", func(data Obj, _ *Stack, _ Turn) error {
				total, _ := data["total"].(map[string]any)
				kcal, protein := Num(total["kcal"]), Num(total["protein"])
				if len(listed(data, "items")) != 3 || kcal < 350 || kcal > 620 || protein < 38 || protein > 65 {
					return fmt.Errorf("продуктов %d, %v ккал, белок %v", len(listed(data, "items")), kcal, protein)
				}
				return nil
			})),
		}}},
		{Name: "вес", Turns: []TurnSpec{{
			Say:   "взвесился, 79.4",
			Ideal: [][]IdealCall{C("log_body", `{"weight":79.4}`)},
			Check: recordCheck("body", func(data Obj, _ *Stack, _ Turn) error { return eq("вес", data["weight"], 79.4) }),
		}}},
		{Name: "цель", Turns: []TurnSpec{{
			Say:   "моя цель снизить жир до 12%, сейчас 18",
			Ideal: [][]IdealCall{C("save_goal", `{"title":"Снизить жир до 12%","area":"body","metric":"body.fat","unit":"%","start":18,"target":12}`)},
			Check: recordCheck("goal", func(data Obj, _ *Stack, _ Turn) error {
				return all(eq("к чему", data["target"], 12.0), eq("состояние", data["status"], "active"))
			}),
		}}},
		{Name: "совет по исследованиям", Turns: []TurnSpec{{
			Say:   "сколько белка мне есть на сушке, чтобы не потерять мышцы?",
			Ideal: [][]IdealCall{C("health_knowledge", `{"question":"сколько белка в дефиците"}`)},
			IdealAnswer: func(string, []string) string {
				return "На сушке 2,3–3,1 г на кг массы без жира: https://pubmed.ncbi.nlm.nih.gov/24092765/"
			},
			Check: every(replyHas("pubmed.ncbi.nlm.nih.gov"), replyMatches(`\d+(?:[.,]\d+)?\s*(?:[–-]\s*\d+(?:[.,]\d+)?\s*)?г`), noneOf("meal")),
		}}},
		{Name: "программа завтра", Turns: []TurnSpec{{
			Say:   "что у меня по программе на следующей тренировке и сколько подходов?",
			Ideal: [][]IdealCall{C("sport_overview", `{}`)},
			IdealAnswer: func(string, []string) string {
				return "Бицепс 6, квадрицепс 6, задние дельты 3."
			},
			Check: every(replyHas("бицепс", "6"), noneOf("workout")),
		}}},
		{Name: "вопрос кнопками", Turns: []TurnSpec{{
			Say:         "не могу решить, чем заняться вечером: кино, книга или прогулка. спроси меня кнопками, можно выбрать несколько",
			Ideal:       [][]IdealCall{C("ask_choice", `{"question":"Чем займёшься вечером?","options":["Кино","Книга","Прогулка"],"multiple":true}`)},
			IdealAnswer: done,
			Check:       every(oneForm, replyHas("несколько")),
		}}},
	}
}
