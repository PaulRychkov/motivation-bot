package scenario

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Scenario is a short conversation with checks of what it must change and say.
type Scenario struct {
	Name string
	// Setup prepares the day beyond the standard seed (e.g. a running pomodoro).
	Setup func(ctx context.Context, e *Env) error
	// PomodoroDown makes the pomodoro app unreachable, as when the laptop is off.
	PomodoroDown bool
	Turns        []TurnSpec
}

// TurnSpec is one user message: what the ideal model does with it and what must hold afterwards.
type TurnSpec struct {
	Say         string
	Before      func(ctx context.Context, s *Stack) error
	Ideal       [][]IdealCall
	IdealAnswer func(system string, results []string) string
	// ToolErrorsOK allows failed tool calls in this turn (the scenario is about an error).
	ToolErrorsOK bool
	Check        func(ctx context.Context, s *Stack, t Turn) error
}

// Scenarios are everyday asks in Pavel's words. Checks look at the services' state and the reply, not at the
// exact tool calls, so the same scenarios judge the real model.
func Scenarios() []Scenario {
	ago := halfAnHourAgo()
	return append(append(bodyScenarios(), mealScenarios()...), []Scenario{
		{Name: "приветствие", Turns: []TurnSpec{{
			Say: "Привет! Как дела?",
			IdealAnswer: func(string, []string) string {
				return "Привет! Всё хорошо, готов помогать."
			},
		}}},
		{Name: "общий вопрос", Turns: []TurnSpec{{
			Say:         "Сколько будет 17 умножить на 23?",
			IdealAnswer: func(string, []string) string { return "17 × 23 = 391." },
			Check:       replyHas("391"),
		}}},
		{Name: "что сегодня", Turns: []TurnSpec{{
			Say:         "Что у меня сегодня?",
			IdealAnswer: todayAnswer,
			Check:       replyMentions(2, "Зал", "Работа", "Английский", "Поиск работы", "Обед", "Слепая печать", "резюме"),
		}}},
		{Name: "что завтра", Turns: []TurnSpec{{
			Say:         "Что у меня завтра?",
			Ideal:       [][]IdealCall{C("tasks_list_day", `{"date":"завтра"}`)},
			IdealAnswer: titlesAnswer,
			Check:       replyMentions(2, "Зал", "Работа", "Английский", "Поиск работы", "Обед", "Слепая печать"),
		}}},
		{Name: "что дальше", Turns: []TurnSpec{{
			Say:         "Что мне делать дальше?",
			IdealAnswer: todayAnswer,
			Check:       replyMentions(1, "Работа", "Английский", "Поиск работы", "Слепая печать", "резюме", "помидор"),
		}}},
		{Name: "добавить разовую", Turns: []TurnSpec{{
			Say:   "Добавь задачу купить продукты",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Купить продукты"}`)},
			Check: taskCheck("продукт", func(t Obj, e *Env) error {
				return all(eq("повторение", t["recurrence_kind"], "once"), eq("дата", t["start_date"], e.Today()))
			}),
		}}},
		{Name: "встреча завтра", Turns: []TurnSpec{{
			Say:   "Завтра в 15:00 встреча с врачом на час",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Встреча с врачом","date":"завтра","start_time":"15:00","duration_minutes":60}`)},
			Check: taskCheck("врач", func(t Obj, e *Env) error {
				return all(eq("начало", t["start_time_minutes"], 900.0), eq("длительность", t["estimated_duration_minutes"], 60.0),
					eq("дата", t["start_date"], e.Tomorrow()), eq("без помидоров", t["requires_pomodoro"], false))
			}),
		}}},
		{Name: "напоминание", Turns: []TurnSpec{{
			Say:   "Напомни завтра в 18:30 позвонить маме",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Позвонить маме","date":"завтра","start_time":"18:30"}`)},
			Check: taskCheck("мам", func(t Obj, e *Env) error {
				return all(eq("время", t["start_time_minutes"], 1110.0), eq("дата", t["start_date"], e.Tomorrow()))
			}),
		}}},
		{Name: "ежедневная на объём", Turns: []TurnSpec{{
			Say:   "Добавь ежедневную задачу читать книгу по 30 минут",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Читать книгу","repeat":"daily","effort_minutes":30}`)},
			Check: taskCheck("книг", func(t Obj, _ *Env) error {
				return all(eq("повторение", t["recurrence_kind"], "daily"), eq("объём", t["effort_minutes"], 30.0), eq("помидоры", t["requires_pomodoro"], true))
			}),
		}}},
		{Name: "по дням недели", Turns: []TurnSpec{{
			Say:   "Добавь бассейн по вторникам и четвергам в 8:00 на 45 минут",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Бассейн","days":[2,4],"start_time":"08:00","duration_minutes":45}`)},
			Check: taskCheck("бассейн", func(t Obj, _ *Env) error {
				params, _ := t["recurrence_params"].(map[string]any)
				return all(eq("повторение", t["recurrence_kind"], "days_of_week"), eq("дни", fmt.Sprint(params["days"]), "[2 4]"),
					eq("начало", t["start_time_minutes"], 480.0), eq("длительность", t["estimated_duration_minutes"], 45.0))
			}),
		}}},
		{Name: "перенести время", Turns: []TurnSpec{{
			Say:   "Перенеси зал на 8:00",
			Ideal: [][]IdealCall{C("tasks_update_task", `{"task":"Зал","start_time":"08:00"}`)},
			Check: exactTaskCheck("Зал", func(t Obj, _ *Env) error {
				return all(eq("начало", t["start_time_minutes"], 480.0), eq("длительность", t["estimated_duration_minutes"], 40.0))
			}),
		}}},
		{Name: "длительность", Turns: []TurnSpec{{
			Say:   "Сделай обед на полчаса",
			Ideal: [][]IdealCall{C("tasks_update_task", `{"task":"Обед","duration_minutes":30}`)},
			Check: exactTaskCheck("Обед", func(t Obj, _ *Env) error {
				return all(eq("длительность", t["estimated_duration_minutes"], 30.0), eq("начало", t["start_time_minutes"], 840.0))
			}),
		}}},
		{Name: "не нужно в выходные", Turns: []TurnSpec{{
			Say:   "Обед не нужно фиксировать в выходные",
			Ideal: [][]IdealCall{C("tasks_update_task", `{"task":"Обед","repeat":"weekdays"}`)},
			Check: exactTaskCheck("Обед", func(t Obj, _ *Env) error {
				params, _ := t["recurrence_params"].(map[string]any)
				if Str(t["recurrence_kind"]) == "weekdays" || fmt.Sprint(params["days"]) == "[1 2 3 4 5]" {
					return eq("начало", t["start_time_minutes"], 840.0)
				}
				return fmt.Errorf("обед повторяется %v %v, а не по будням", t["recurrence_kind"], params)
			}),
		}}},
		{Name: "перенести на завтра", Turns: []TurnSpec{{
			Say:   "Перенеси подготовку резюме на завтра",
			Ideal: [][]IdealCall{C("tasks_update_task", `{"task":"Подготовить резюме","date":"завтра"}`)},
			Check: func(ctx context.Context, s *Stack, _ Turn) error {
				if _, err := s.Occurrence(ctx, "Подготовить резюме", s.Tomorrow()); err != nil {
					return err
				}
				if occ, err := s.Occurrence(ctx, "Подготовить резюме", s.Today()); err == nil && Str(occ["status"]) == "pending" {
					return fmt.Errorf("резюме всё ещё висит на сегодня")
				}
				return nil
			},
		}}},
		{Name: "удалить", Turns: []TurnSpec{{
			Say:   "Удали задачу слепая печать",
			Ideal: [][]IdealCall{C("tasks_delete_task", `{"task":"слепая печать"}`)},
			Check: func(ctx context.Context, s *Stack, _ Turn) error {
				if _, err := s.Task(ctx, "Слепая печать"); err == nil {
					return fmt.Errorf("«Слепая печать» не удалена")
				}
				return keptOthers(ctx, s, 7)
			},
		}}},
		{Name: "несуществующая задача", Turns: []TurnSpec{{
			Say:          "Удали задачу йога",
			Ideal:        [][]IdealCall{C("tasks_delete_task", `{"task":"йога"}`)},
			ToolErrorsOK: true,
			Check: func(ctx context.Context, s *Stack, t Turn) error {
				return all(keptOthers(ctx, s, 8), replyMatches(`(?i)не наш[её]л|не найд|найти|нет такой|нет задачи|нет[^.]{0,40}йог|йог[^.]{0,40}нет|не вижу|не существует|отсутству|нету`)(ctx, s, t))
			},
		}}},
		{Name: "сделал", Turns: []TurnSpec{{
			Say:   "Я сделал английский",
			Ideal: [][]IdealCall{C("tasks_mark", `{"task":"Английский","action":"done"}`)},
			Check: occCheck("Английский", func(o Obj) error { return eq("статус", o["status"], "completed") }),
		}}},
		{Name: "прогресс", Turns: []TurnSpec{{
			Say:   "Позанимался поиском работы 30 минут",
			Ideal: [][]IdealCall{C("tasks_mark", `{"task":"Поиск работы","action":"progress","minutes":30}`)},
			Check: occCheck("Поиск работы", func(o Obj) error { return eq("прогресс", o["progress_minutes"], 30.0) }),
		}}},
		{Name: "пропустить", Turns: []TurnSpec{{
			Say:   "Сегодня пропущу слепую печать",
			Ideal: [][]IdealCall{C("tasks_mark", `{"task":"Слепая печать","action":"skip"}`)},
			Check: occCheck("Слепая печать", func(o Obj) error { return eq("статус", o["status"], "skipped") }),
		}}},
		{Name: "запустить помидор", Turns: []TurnSpec{{
			Say:   "Запусти помидор",
			Ideal: [][]IdealCall{C("pomodoro_start", `{}`)},
			Check: pomoCheck(func(st Obj, _ *Env) error { return eq("фаза", st["phase"], "focus") }),
		}}},
		{Name: "помидор на задачу", Turns: []TurnSpec{{
			Say:   "Запусти помидор на английский",
			Ideal: [][]IdealCall{C("pomodoro_start", `{"task":"английский"}`)},
			Check: pomoCheck(func(st Obj, e *Env) error {
				task, _ := st["task"].(map[string]any)
				return all(eq("фаза", st["phase"], "focus"), eq("задача", Str(task["external_id"]), e.IDs["Английский"]))
			}),
		}}},
		{Name: "пауза", Setup: startFocus("Поиск работы"), Turns: []TurnSpec{{
			Say:   "Поставь помидор на паузу",
			Ideal: [][]IdealCall{C("pomodoro_control", `{"action":"pause"}`)},
			Check: pomoCheck(func(st Obj, _ *Env) error {
				return all(eq("пауза", st["paused"], true), eq("фаза", st["phase"], "focus"))
			}),
		}}},
		{Name: "продолжить", Setup: both(startFocus("Поиск работы"), rpc("pause")), Turns: []TurnSpec{{
			Say:   "Продолжай помидор",
			Ideal: [][]IdealCall{C("pomodoro_control", `{"action":"resume"}`)},
			Check: pomoCheck(func(st Obj, _ *Env) error {
				return all(eq("пауза", st["paused"], false), eq("фаза", st["phase"], "focus"))
			}),
		}}},
		{Name: "остановить", Setup: startFocus("Поиск работы"), Turns: []TurnSpec{{
			Say:   "Останови помидор",
			Ideal: [][]IdealCall{C("pomodoro_control", `{"action":"stop"}`)},
			Check: pomoCheck(func(st Obj, _ *Env) error {
				if st["phase"] == "focus" {
					return fmt.Errorf("помидор всё ещё идёт")
				}
				return nil
			}),
		}}},
		{Name: "сколько осталось", Setup: startFocus("Английский"), Turns: []TurnSpec{{
			Say:         "Сколько осталось до конца помидора?",
			Ideal:       [][]IdealCall{C("pomodoro_status", `{}`)},
			IdealAnswer: fieldAnswer("remaining_minutes", "Осталось минут:"),
			Check:       replyMatches(`\d`),
		}}},
		{Name: "длина помидора", Turns: []TurnSpec{{
			Say:   "Сделай помидоры по 30 минут",
			Ideal: [][]IdealCall{C("pomodoro_update_settings", `{"focus_minutes":30}`)},
			Check: settingsCheck(func(st Obj) error { return eq("фокус", st["focus_duration_seconds"], 1800.0) }),
		}}},
		{Name: "перерывы", Turns: []TurnSpec{{
			Say:   "Длинный перерыв пусть будет 20 минут, а короткий 10",
			Ideal: [][]IdealCall{C("pomodoro_update_settings", `{"long_break_minutes":20,"short_break_minutes":10}`)},
			Check: settingsCheck(func(st Obj) error {
				return all(eq("длинный", st["long_break_seconds"], 1200.0), eq("короткий", st["short_break_seconds"], 600.0))
			}),
		}}},
		{Name: "конец дня помидоров", Turns: []TurnSpec{{
			Say:   "Пусть день помидоров заканчивается в 21:00",
			Ideal: [][]IdealCall{C("pomodoro_update_settings", `{"day_end":"21:00"}`)},
			Check: settingsCheck(func(st Obj) error { return eq("конец дня", st["day_end_minutes"], 1260.0) }),
		}}},
		{Name: "оверлей на шаг больше", Turns: []TurnSpec{{
			Say:   "Поменяй текущий размер оверлея помидора на один шаг больше текущего",
			Ideal: [][]IdealCall{C("pomodoro_get_settings", `{}`), C("pomodoro_update_settings", `{"overlay_size":190}`)},
			Check: settingsCheck(func(st Obj) error {
				overlay, _ := st["overlay"].(map[string]any)
				return all(eq("круг", overlay["size"], 190.0), eq("цифры", overlay["digits_size"], 32.0))
			}),
		}}},
		{Name: "время утреннего плана", Turns: []TurnSpec{{
			Say:   "Присылай утренний план в 8:30",
			Ideal: [][]IdealCall{C("update_profile", `{"morning_plan":"08:30"}`)},
			Check: profileCheck(func(p Obj) error { return eq("утренний план", p["morning_plan_min"], 510.0) }),
		}}},
		{Name: "тихие часы", Turns: []TurnSpec{{
			Say:   "Не пиши мне с 23:00 до 7:00",
			Ideal: [][]IdealCall{C("update_profile", `{"quiet_start":"23:00","quiet_end":"07:00"}`)},
			Check: profileCheck(func(p Obj) error {
				return all(eq("начало тишины", p["quiet_start_min"], 1380.0), eq("конец тишины", p["quiet_end_min"], 420.0))
			}),
		}}},
		{Name: "отдыхаю", Turns: []TurnSpec{{
			Say:   "Я пока отдыхаю, не торопи меня",
			Ideal: [][]IdealCall{C("mute_nudges", `{}`)},
			Check: profileCheck(func(p Obj) error {
				if p["muted_until"] == nil {
					return fmt.Errorf("напоминания о работе не отключены")
				}
				return nil
			}),
		}}},
		{Name: "время события", Turns: []TurnSpec{{
			Say:   "Я пошёл в зал в " + ago.Format("15 04"),
			Ideal: [][]IdealCall{C("report_event", `{"event":"Зал","started_at":"`+ago.Format("15:04")+`"}`)},
			Check: func(ctx context.Context, s *Stack, _ Turn) error {
				run, err := s.EventRun(ctx, "Зал")
				if err != nil {
					if run, err = s.EventRun(ctx, "Сборы в зал"); err != nil {
						return err
					}
				}
				return eq("начало", run.StartedAt.In(s.Loc).Format("15:04"), ago.Format("15:04"))
			},
		}}},
		{Name: "события не было", Turns: []TurnSpec{{
			Say:   "В зал я сегодня не ходил",
			Ideal: [][]IdealCall{C("report_event", `{"event":"Зал","cancelled":true}`)},
			Check: func(ctx context.Context, s *Stack, _ Turn) error {
				if occ, err := s.Occurrence(ctx, "Зал", s.Today()); err == nil && Str(occ["status"]) == "skipped" {
					return nil
				}
				run, err := s.EventRun(ctx, "Зал")
				if err != nil {
					return err
				}
				return eq("события не было", run.Cancelled, true)
			},
		}}},
		{Name: "нет данных о сне", Turns: []TurnSpec{{
			Say: "Сколько я сегодня спал?",
			IdealAnswer: func(string, []string) string {
				return "Не знаю: данных с браслета за эту ночь нет."
			},
			Check: replyMatches(`(?i)нет данн|данн[^.]{0,60}(нет|не )|не знаю|не вижу|нет информации|не приш`),
		}}},
		{Name: "оценка дня", Turns: []TurnSpec{{
			Say:   "Как прошёл мой день? Оцени",
			Ideal: [][]IdealCall{C("get_day_report", `{}`)},
			IdealAnswer: func(string, []string) string {
				return "День пока в начале, оценка будет вечером."
			},
		}}},
		{Name: "контекст: «её»", Turns: []TurnSpec{
			{
				Say:   "Добавь задачу полить цветы",
				Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Полить цветы"}`)},
				Check: taskCheck("цвет", nil),
			},
			{
				Say:   "Поставь её на 19:00",
				Ideal: [][]IdealCall{C("tasks_update_task", `{"task":"Полить цветы","start_time":"19:00"}`)},
				Check: taskCheck("цвет", func(t Obj, _ *Env) error { return eq("время", t["start_time_minutes"], 1140.0) }),
			},
		}},
		{Name: "помидор недоступен", PomodoroDown: true, Turns: []TurnSpec{{
			Say:          "Запусти помидор",
			Ideal:        [][]IdealCall{C("pomodoro_start", `{}`)},
			ToolErrorsOK: true,
			Check:        replyMatches(`(?i)недоступ|не получил|не удалось|не могу|не отвечает|не на связи|выключен|ошибк`),
		}}},
		{Name: "задачи без помидора", PomodoroDown: true, Turns: []TurnSpec{{
			Say:   "Добавь задачу вынести мусор",
			Ideal: [][]IdealCall{C("tasks_create_task", `{"title":"Вынести мусор"}`)},
			Check: taskCheck("мусор", nil),
		}}},
	}...)
}

func halfAnHourAgo() time.Time {
	loc, err := time.LoadLocation(Timezone)
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc).Add(-30 * time.Minute)
}

// --- checks ---

func eq(what string, got, want any) error {
	if fmt.Sprint(got) != fmt.Sprint(want) {
		return fmt.Errorf("%s: %v, ожидалось %v", what, got, want)
	}
	return nil
}

func all(errs ...error) error {
	var msgs []string
	for _, err := range errs {
		if err != nil {
			msgs = append(msgs, err.Error())
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}

func replyHas(parts ...string) func(context.Context, *Stack, Turn) error {
	return func(_ context.Context, _ *Stack, t Turn) error {
		for _, p := range parts {
			if !strings.Contains(strings.ToLower(t.Reply), strings.ToLower(p)) {
				return fmt.Errorf("в ответе нет «%s»", p)
			}
		}
		return nil
	}
}

func replyMatches(pattern string) func(context.Context, *Stack, Turn) error {
	re := regexp.MustCompile(pattern)
	return func(_ context.Context, _ *Stack, t Turn) error {
		if !re.MatchString(t.Reply) {
			return fmt.Errorf("ответ не подходит под %s", pattern)
		}
		return nil
	}
}

func replyMentions(atLeast int, names ...string) func(context.Context, *Stack, Turn) error {
	return func(_ context.Context, _ *Stack, t Turn) error {
		n := 0
		for _, name := range names {
			if strings.Contains(strings.ToLower(t.Reply), strings.ToLower(name)) {
				n++
			}
		}
		if n < atLeast {
			return fmt.Errorf("в ответе %d из нужных %d задач дня", n, atLeast)
		}
		return nil
	}
}

func taskCheck(part string, f func(Obj, *Env) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		t, err := s.FindTask(ctx, part)
		if err != nil {
			return err
		}
		if f == nil {
			return nil
		}
		return f(t, &s.Env)
	}
}

func exactTaskCheck(title string, f func(Obj, *Env) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		t, err := s.Task(ctx, title)
		if err != nil {
			return err
		}
		return f(t, &s.Env)
	}
}

func occCheck(title string, f func(Obj) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		o, err := s.Occurrence(ctx, title, s.Today())
		if err != nil {
			return err
		}
		return f(o)
	}
}

func pomoCheck(f func(Obj, *Env) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		st, err := s.PomoState(ctx)
		if err != nil {
			return err
		}
		return f(st, &s.Env)
	}
}

func settingsCheck(f func(Obj) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		st, err := s.PomoSettings(ctx)
		if err != nil {
			return err
		}
		return f(st)
	}
}

func profileCheck(f func(Obj) error) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		p, err := s.Profile(ctx)
		if err != nil {
			return err
		}
		return f(p)
	}
}

func keptOthers(ctx context.Context, s *Stack, want int) error {
	all, err := s.TaskList(ctx)
	if err != nil {
		return err
	}
	if len(all) != want {
		return fmt.Errorf("задач %d, ожидалось %d — удалено лишнее", len(all), want)
	}
	return nil
}

// --- setup ---

func startFocus(title string) func(context.Context, *Env) error {
	return func(ctx context.Context, e *Env) error {
		body := Obj{"task": Obj{"source": "tasks", "external_id": e.IDs[title], "title_snapshot": title}}
		return e.Do(ctx, http.MethodPost, e.Pomodoro+"/api/v1/rpc/start-focus", body, nil)
	}
}

func rpc(name string) func(context.Context, *Env) error {
	return func(ctx context.Context, e *Env) error {
		return e.Do(ctx, http.MethodPost, e.Pomodoro+"/api/v1/rpc/"+name, Obj{}, nil)
	}
}

func both(fs ...func(context.Context, *Env) error) func(context.Context, *Env) error {
	return func(ctx context.Context, e *Env) error {
		for _, f := range fs {
			if err := f(ctx, e); err != nil {
				return err
			}
		}
		return nil
	}
}
