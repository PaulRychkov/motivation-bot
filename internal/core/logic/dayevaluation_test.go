package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	evaluatedDate = "2026-12-11"
	dayBefore     = "2026-12-10"

	gapStaleBand   = "О тренировке за сегодня ничего не известно: данные браслета есть только по 11.12 06:00. Открой Mi Fitness, данные подтянутся, или напиши, что делал"
	scoredDiet     = "Рацион: вчера 72 из 100 (хорошо), за 7 дней 68 (средне)"
	dietMainLosses = "Балл рациона снижают (за неделю, в среднем в день): клетчатка 14 из 30 г, соль 8,1 г при норме 5. Добавь овощей, бобовых или цельного зерна"
	eatenToday     = "Еда: 2150 из 2030 ккал, белок 144 из 152 г — в норме"
)

func sampleProgram() tasksclient.Program {
	group := func(name string, sets int) tasksclient.PlannedGroup {
		return tasksclient.PlannedGroup{Name: name, Sets: sets}
	}
	day := func(title string, groups ...tasksclient.PlannedGroup) tasksclient.ProgramDay {
		return tasksclient.ProgramDay{Title: title, Groups: groups}
	}
	return tasksclient.Program{Title: "Три дня", Days: []tasksclient.ProgramDay{
		day("Спина и бицепс", group("Спина", 4), group("Бицепс", 3)),
		day("Грудь и трицепс", group("Грудь", 4), group("Трицепс", 3)),
		day("Ноги и плечи", group("Ноги", 5), group("Плечи", 3)),
	}}
}

func sets(name string, count int) tasksclient.DoneGroup {
	return tasksclient.DoneGroup{Name: name, Sets: count}
}

func workoutRecord(date, status string, groups ...tasksclient.DoneGroup) tasksclient.Record {
	data, _ := json.Marshal(tasksclient.Workout{Title: "Зал", Type: "strength", Status: status, Groups: groups})
	return tasksclient.Record{ID: date, Kind: tasksclient.RecordWorkout, Date: date, Data: data}
}

func sampleTraining(today ...tasksclient.Record) *TrainingFacts {
	out := &TrainingFacts{
		Program:   sampleProgram(),
		PlanKnown: true,
		Planned:   map[string]bool{"2026-12-07": true, "2026-12-09": true, evaluatedDate: true},
		Days:      map[string]*TrainingDay{},
	}
	earlier := []tasksclient.Record{
		workoutRecord("2026-12-07", "completed", sets("Грудь", 4), sets("Трицепс", 3)),
		workoutRecord("2026-12-09", tasksclient.WorkoutMeasured),
	}
	for _, r := range append(earlier, today...) {
		if out.Days[r.Date] == nil {
			out.Days[r.Date] = &TrainingDay{}
		}
		out.Days[r.Date].AddRecord(r)
	}
	return out
}

func evaluationDay(withGym bool, workouts ...HealthSession) DayReportInput {
	events := []PlanEvent{{TaskID: "lunch", Title: "Обед", StartMin: 840, DurationMin: 60, ActivityKind: ActivityRest}}
	if withGym {
		events = append(events, PlanEvent{TaskID: "gym", Title: "Зал", StartMin: 430, DurationMin: 70, ActivityKind: ActivityUseful, MeasuredBy: MeasuredByWorkout})
	}
	night := HealthSession{Kind: PhoneSleep, RecordID: "night", Start: evAt(0, 0), End: evAt(6, 0)}
	day := EventDay{Day: evAt(0, 0), Events: events}
	day.Phases = RealizeEvents(RealizeInput{Day: day.Day, Events: events, Workouts: workouts, Now: evAt(22, 0)})
	in := eventReportInput(day, append([]HealthSession{night}, workouts...))
	in.DayOpen = true
	return in
}

func sampleBandWorkout() HealthSession {
	return bandWorkout("w1", "strength_training", evAt(7, 15), evAt(8, 25))
}

func scorePart(key, title, unit string, points, max, fact, target float64) tasksclient.ScorePart {
	return tasksclient.ScorePart{Key: key, Title: title, Unit: unit, Points: points, Max: max, Fact: &fact, Target: target}
}

func scored(score float64, word string) tasksclient.Rating {
	return tasksclient.Rating{Score: &score, ScoreWord: word, ScoreParts: []tasksclient.ScorePart{
		scorePart("kcal", "Калории", "ккал", 20, 20, 2040, 2030),
		scorePart("protein", "Белок", "г", 19, 20, 149, 152),
		scorePart("fiber", "Клетчатка", "г", 4, 12, 14, 30),
		scorePart("salt", "Соль", "г", 3, 8, 8.1, 5),
		scorePart("added_sugar", "Добавленный сахар", "г", 6, 8, 40, 25),
	}}
}

func eaten(date string, meals int, rating tasksclient.Rating) tasksclient.DayFood {
	return tasksclient.DayFood{Date: date, Meals: meals, Rating: rating}
}

func sampleDiet() *DietFacts {
	open := tasksclient.Rating{ScoreNote: "день не закончен — оценка будет, когда он пройдёт"}
	return &DietFacts{
		Today: tasksclient.Nutrition{Days: []tasksclient.DayFood{eaten(evaluatedDate, 3, open)}},
		Past:  tasksclient.Nutrition{Days: []tasksclient.DayFood{eaten(dayBefore, 3, scored(72, "хорошо"))}, Rating: scored(68, "средне")},
	}
}

func withFood(in DayReportInput) DayReportInput {
	in.Food = &FoodLine{Meals: 3, Kcal: 2150, KcalGoal: 2030, Protein: 144, ProteinGoal: 152}
	in.Diet = sampleDiet()
	return in
}

func trainedDay(today ...tasksclient.Record) DayReportInput {
	in := withFood(evaluationDay(true, sampleBandWorkout()))
	in.Training = sampleTraining(today...)
	return in
}

func planDoneDay() DayReportInput {
	return trainedDay(workoutRecord(evaluatedDate, "completed", sets("Грудь", 4), sets("Трицепс", 3)))
}

func partDoneDay() DayReportInput {
	return trainedDay(workoutRecord(evaluatedDate, "completed", sets("Грудь", 2)))
}

func silentBandDay() DayReportInput {
	in := withFood(evaluationDay(true))
	in.Training = sampleTraining()
	return in
}

func TestTheReportEvaluatesFoodAndTraining(t *testing.T) {
	unscored := func() DayReportInput {
		in := planDoneDay()
		thin := tasksclient.Rating{ScoreNote: "записано меньше половины нормы калорий — похоже, записано не всё"}
		in.Diet.Past = tasksclient.Nutrition{Days: []tasksclient.DayFood{eaten(dayBefore, 1, thin)}, Rating: tasksclient.Rating{ScoreNote: "мало записей — полных дней с едой 0, нужно 3"}}
		return in
	}
	hungry := func() DayReportInput {
		in := planDoneDay()
		in.Food, in.Diet = nil, &DietFacts{}
		return in
	}
	skipped := func() DayReportInput {
		in := silentBandDay()
		in.Training = sampleTraining(workoutRecord(evaluatedDate, tasksclient.WorkoutSkipped))
		in.Told = []ToldWorkout{{Skipped: true}}
		return in
	}
	rest := func() DayReportInput {
		in := withFood(evaluationDay(false))
		in.Training = sampleTraining()
		delete(in.Training.Planned, evaluatedDate)
		return in
	}
	cases := map[string]struct {
		in            DayReportInput
		want, without []string
	}{
		"scored food": {
			in:   planDoneDay(),
			want: []string{eatenToday, scoredDiet, dietMainLosses},
		},
		"no score says why": {
			in:      unscored(),
			want:    []string{eatenToday, "Рацион: за вчера без оценки (записано меньше половины нормы калорий"},
			without: []string{"снижа", "из 100"},
		},
		"no food": {
			in:      hungry(),
			want:    []string{"Еда за 7 дней не записана — оценивать нечего"},
			without: []string{"Рацион", "снижа", "Еда сегодня"},
		},
		"the plan is done": {
			in:      planDoneDay(),
			want:    []string{"По программе «Грудь и трицепс» сделано всё, 7 из 7 подходов", "Тренировок за 7 дней: 3, по плану 3"},
			without: []string{"не было:", "меньше плана"},
		},
		"a part is done": {
			in: partDoneDay(),
			want: []string{
				"По программе «Грудь и трицепс»: 2 из 7 подходов; не было: трицепс; меньше плана: грудь на 2",
				"неполная: 2 из 7 подходов",
			},
		},
		"no sets recorded": {
			in:      trainedDay(),
			want:    []string{"Состав тренировки не записан, с планом сверить нечего", "Упражнения записаны у 1 из 3, там нет: спина, бицепс, ноги, плечи; ещё 2 не описаны"},
			without: []string{"не было:", "меньше плана", "По программе"},
		},
		"the band has not come": {
			in:      silentBandDay(),
			want:    []string{gapStaleBand, "Тренировок за 7 дней до сегодня: 2, по плану 2"},
			without: []string{"пропущен", "пришлась на сон", "Состав", "Не видно: тренировка"},
		},
		"skipped and told": {
			in:      skipped(),
			want:    []string{"Тренировок за 7 дней: 2, по плану 3"},
			without: []string{"ничего не известно", "без тренировки", "По программе"},
		},
		"rest by the program": {
			in:      rest(),
			want:    []string{"Сегодня по плану без тренировки. Тренировок за 7 дней: 2, по плану 2"},
			without: []string{"ничего не известно", "По программе", "пропущен"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			text := RenderDayReport(BuildDayReport(c.in))
			t.Logf("\n%s", text)
			for _, want := range c.want {
				if !strings.Contains(text, want) {
					t.Errorf("нет %q в отчёте:\n%s", want, text)
				}
			}
			for _, gone := range c.without {
				if strings.Contains(text, gone) {
					t.Errorf("лишнее %q в отчёте:\n%s", gone, text)
				}
			}
		})
	}
}

func TestAGroupMissedTodayIsNamedOnce(t *testing.T) {
	in := partDoneDay()
	delete(in.Training.Days, "2026-12-07")
	review := BuildDayReport(in).Training
	said := strings.Join(review.lines(), "\n")
	if strings.Count(said, "трицепс")+strings.Count(said, "Трицепс") != 2 || !strings.Contains(said, "там нет: спина, бицепс, ноги, плечи") {
		t.Errorf("трицепс назван в строке дня и в названии дня программы, в строке недели его быть не должно:\n%s", said)
	}
}

func TestAWorkoutKnownFromTheRecordDoesNotHideTheMissingNight(t *testing.T) {
	in := silentBandDay()
	in.Health = nil
	covered := evAt(22, 0)
	in.Phone = &PhoneTimeline{Events: 5, CoveredUntil: &covered}
	in.Training = sampleTraining(workoutRecord(evaluatedDate, tasksclient.WorkoutMeasured))
	text := RenderDayReport(BuildDayReport(in))
	if !strings.Contains(text, "сон за ночь") || strings.Contains(text, "О тренировке") {
		t.Errorf("the training is known, the night is not:\n%s", text)
	}
}

func eveningWorkout() HealthSession {
	return bandWorkout("evening", "strength_training", evAt(19, 0), evAt(20, 10))
}

func TestATrainingMovedToAnotherHourIsDone(t *testing.T) {
	in := withFood(evaluationDay(true, eveningWorkout()))
	in.Training = sampleTraining()
	in.DayOpen, in.BandKnownUntil = false, &in.To
	text := RenderDayReport(BuildDayReport(in))
	if !strings.Contains(text, "Тренировка 19:00–20:10") || strings.Contains(text, "пропущен") || strings.Contains(text, "пришлась на сон") {
		t.Errorf("the gym planned for 07:10 was done in the evening:\n%s", text)
	}
}

func TestTheLastTrainingIsTheLatestOfAnyHourAndSource(t *testing.T) {
	in := silentBandDay()
	long := time.Date(2026, 11, 20, 19, 0, 0, 0, eventLoc)
	in.DayOpen, in.BandKnownUntil, in.LastWorkout = false, &in.To, &long
	text := RenderDayReport(BuildDayReport(in))
	if !strings.Contains(text, "последняя тренировка 09.12") {
		t.Errorf("the record of 09.12 is later than the band workout of 20.11:\n%s", text)
	}
}

func lateIdleDay() DayReportInput {
	in := lateDay()
	woke := rv(15, 9, 55)
	in.From, in.DayOpen = woke, true
	in.Wake = DayWake{At: woke, Source: WakeBySleep}
	in.Health = []HealthSession{{Kind: PhoneSleep, RecordID: "night", Start: rv(15, 3, 49), End: woke}}
	in.Laptop = &LaptopReport{Segments: 1, Timeline: []LaptopSpan{{Start: woke, End: rv(15, 22, 0), Kind: "inactive_screen"}}}
	for range 19 {
		in.History = append(in.History, DayReport{wakeLate: 4 * time.Hour})
	}
	in.Training = sampleTraining()
	in.Training.Days, in.Training.Planned = map[string]*TrainingDay{}, map[string]bool{}
	for _, date := range []string{"2026-12-10", "2026-12-11", "2026-12-12", "2026-12-13", "2026-12-14", "2026-12-15"} {
		in.Training.Planned[date] = true
		if date != in.Date {
			in.Training.Days[date] = &TrainingDay{}
			in.Training.Days[date].AddBandWorkout("strength_training", "19:00")
		}
	}
	return in
}

func TestALateIdleDaySaysEachThingOnceAndNothingAboutAMissedGym(t *testing.T) {
	text := RenderDayReport(BuildDayReport(lateIdleDay()))
	t.Logf("\n%s", text)
	for _, want := range []string{
		"Подъём в 09:55, на 3 ч 55 мин позже плана (20-й день подряд)",
		"О тренировке за сегодня ничего не известно: данные браслета есть только по 15.12 09:55",
		"Тренировок за 7 дней до сегодня: 5, по плану 5",
		"За день ни минуты полезной работы",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	for said, fact := range map[string]string{"the sleep start": "03:49", "the idle day": "полезно"} {
		if n := strings.Count(text, fact); n != 1 {
			t.Errorf("%s is said %d times:\n%s", said, n, text)
		}
	}
	for _, gone := range []string{"пришлась на сон", "пропущен"} {
		if strings.Contains(text, gone) {
			t.Errorf("лишнее %q в отчёте:\n%s", gone, text)
		}
	}
}

func TestTheEvaluationStaysShort(t *testing.T) {
	bare := planDoneDay()
	bare.Training, bare.Diet = nil, nil
	lines := func(in DayReportInput) int {
		return len(strings.Split(RenderDayReport(BuildDayReport(in)), "\n"))
	}
	for name, in := range map[string]DayReportInput{"plan done": planDoneDay(), "part done": partDoneDay(), "silent band": silentBandDay()} {
		if more := lines(in) - lines(bare); more > 6 {
			t.Errorf("%s: оценка удлинила отчёт на %d строк", name, more)
		}
	}
}

func TestOpenEndedGroupsAreNotCalledShort(t *testing.T) {
	program := sampleProgram()
	cases := map[string]struct {
		group   tasksclient.DoneGroup
		unnamed bool
		missing int
	}{
		"no count":     {group: sets("Грудь", 0), unnamed: true},
		"at least one": {group: tasksclient.DoneGroup{Name: "Грудь", Sets: 1, Partial: true}, unnamed: true},
		"an exercise without a count beside a counted one": {group: tasksclient.DoneGroup{Name: "Грудь", Sets: 3, Exercises: []tasksclient.DoneExercise{{Name: "Жим", Sets: 3}, {Name: "Разводка"}}}, unnamed: true},
		"an exact smaller count":                           {group: sets("Грудь", 1), missing: 3},
		"an open count over the plan":                      {group: tasksclient.DoneGroup{Name: "Грудь", Sets: 4, Partial: true}},
	}
	for name, c := range cases {
		match := CompareWithProgram(program, 1, []tasksclient.DoneGroup{c.group, sets("Трицепс", 3)})
		short := 0
		for _, g := range match.Missing {
			short += g.Sets
		}
		if got := len(match.Unnamed) == 1; got != c.unnamed || short != c.missing {
			t.Errorf("%s: unnamed %v, missing %+v", name, match.Unnamed, match.Missing)
		}
	}
}
