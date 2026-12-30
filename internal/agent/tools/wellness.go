package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	historyWorkouts = 14
	historyMeals    = 20
	periodMeals     = 5000
	dishesListed    = 10
	goalNotesShown  = 3
	authorBot       = "бот"
	sourceWords     = "со слов Павла"
)

type Wellness struct {
	c     *restClient
	tasks *tasksclient.Client
	now   Clock
	today Clock

	journal func(context.Context, models.JournalQuery) (models.Journal, error)
}

func NewWellness(base string, now, today Clock) *Wellness {
	return &Wellness{c: newRestClient("tasks", base), tasks: tasksclient.New(base), now: now, today: today}
}

func (w *Wellness) read(ctx context.Context, path string, query url.Values, out any) error {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	raw, err := w.c.do(ctx, http.MethodGet, "/api/v1"+path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("ответ %s: %w", path, err)
	}
	return nil
}

func (w *Wellness) write(ctx context.Context, method, path string, body any) (tasksclient.Record, error) {
	raw, err := w.c.do(ctx, method, "/api/v1"+path, body)
	if err != nil {
		return tasksclient.Record{}, err
	}
	var out tasksclient.Record
	return out, json.Unmarshal(raw, &out)
}

type measure struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

type bodySummary struct {
	Profile struct {
		Sex        string  `json:"sex"`
		BirthDate  string  `json:"birth_date"`
		Height     float64 `json:"height"`
		ExtraWater float64 `json:"extra_water"`
		Note       string  `json:"note"`
	} `json:"profile"`
	Weight      *measure             `json:"weight"`
	Height      *measure             `json:"height"`
	Fat         *measure             `json:"fat"`
	RestingHR   *measure             `json:"resting_hr"`
	FatMass     float64              `json:"fat_mass"`
	DryLean     float64              `json:"dry_lean"`
	BMR         float64              `json:"bmr"`
	TDEE        float64              `json:"tdee"`
	WeeklyTrend *float64             `json:"weekly_trend"`
	History     map[string][]measure `json:"history"`
}

type goalNote struct {
	At    time.Time `json:"at"`
	Text  string    `json:"text"`
	Value *float64  `json:"value,omitempty"`
	By    string    `json:"by,omitempty"`
}

type goal struct {
	Title    string     `json:"title"`
	Area     string     `json:"area"`
	Metric   string     `json:"metric,omitempty"`
	Unit     string     `json:"unit,omitempty"`
	Start    *float64   `json:"start,omitempty"`
	Current  *float64   `json:"current,omitempty"`
	Target   *float64   `json:"target,omitempty"`
	Deadline string     `json:"deadline,omitempty"`
	Status   string     `json:"status"`
	Author   string     `json:"author,omitempty"`
	Details  string     `json:"details,omitempty"`
	Log      []goalNote `json:"log"`
}

type goalView struct {
	ID       string          `json:"id"`
	Date     string          `json:"date"`
	Data     json.RawMessage `json:"data"`
	Goal     goal            `json:"goal"`
	DaysLeft *int            `json:"days_left"`
}

type plannedWorkout struct {
	Date   string                     `json:"date"`
	Title  string                     `json:"title"`
	Groups []tasksclient.PlannedGroup `json:"groups"`
}

type sportSummary struct {
	Program *tasksclient.Record `json:"program"`
	Next    *plannedWorkout     `json:"next"`
	Last    []struct {
		Name   string  `json:"name"`
		Group  string  `json:"group"`
		Date   string  `json:"date"`
		Sets   int     `json:"sets"`
		Weight float64 `json:"weight"`
		Reps   int     `json:"reps"`
	} `json:"last"`
	Workouts int `json:"workouts"`
}

type nutrient struct {
	Key     string  `json:"key"`
	Title   string  `json:"title"`
	Unit    string  `json:"unit"`
	Group   string  `json:"group"`
	Average float64 `json:"average"`
	Target  float64 `json:"target"`
	Status  string  `json:"status"`
	Known   float64 `json:"known"`
}

type dayFood struct {
	Date    string             `json:"date"`
	Meals   int                `json:"meals"`
	Total   map[string]float64 `json:"total"`
	Partial bool               `json:"partial"`
	Score   *float64           `json:"score"`
	Parts   []scorePart        `json:"score_parts"`
}

type nutritionSummary struct {
	From       string `json:"from"`
	To         string `json:"to"`
	LoggedDays int    `json:"logged_days"`
	Targets    struct {
		Values  map[string]float64 `json:"values"`
		Mode    string             `json:"mode"`
		Deficit float64            `json:"deficit"`
		Why     string             `json:"why"`
	} `json:"targets"`
	Days      []dayFood  `json:"days"`
	Nutrients []nutrient `json:"nutrients"`
	Findings  []struct {
		Text string `json:"text"`
	} `json:"findings"`
	Score     *float64    `json:"score"`
	Parts     []scorePart `json:"score_parts"`
	ScoreNote string      `json:"score_note"`
}

type scorePart struct {
	Title  string  `json:"title"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	Note   string  `json:"note"`
}

func scoreText(score *float64, parts []scorePart) string {
	if score == nil || len(parts) == 0 {
		return ""
	}
	var words []string
	for _, p := range parts {
		line := fmt.Sprintf("%s %s из %s", p.Title, figure(p.Points), figure(p.Max))
		if p.Note != "" {
			line += " (" + p.Note + ")"
		}
		words = append(words, line)
	}
	return fmt.Sprintf("%s из 100: %s", figure(*score), strings.Join(words, "; "))
}

func figure(v float64) string {
	return strings.Replace(strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64), ".", ",", 1)
}

func shortID(id string) string {
	if len(id) < 8 {
		return "#" + id
	}
	return "#" + id[:8]
}

func dayWords(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.Format("02.01") + " (" + weekdayShort[d.Weekday()] + ")"
}

var weekdayShort = [...]string{"вс", "пн", "вт", "ср", "чт", "пт", "сб"}

func (w *Wellness) goals(ctx context.Context) ([]goalView, error) {
	var out []goalView
	return out, w.read(ctx, "/goals", nil, &out)
}

func (g goalView) words(loc *time.Location) string {
	var b strings.Builder
	b.WriteString(g.Goal.Title)
	switch {
	case g.Goal.Current != nil && g.Goal.Target != nil:
		fmt.Fprintf(&b, ": сейчас %s%s, нужно %s%s", figure(*g.Goal.Current), g.Goal.Unit, figure(*g.Goal.Target), g.Goal.Unit)
	case g.Goal.Target != nil:
		fmt.Fprintf(&b, ": нужно %s%s", figure(*g.Goal.Target), g.Goal.Unit)
	}
	if g.Goal.Deadline != "" {
		b.WriteString(", срок " + g.Goal.Deadline)
	}
	if g.Goal.Details != "" {
		b.WriteString(". " + strings.TrimSuffix(g.Goal.Details, "."))
	}
	b.WriteString(".")
	for _, n := range g.Goal.Log[max(0, len(g.Goal.Log)-goalNotesShown):] {
		fmt.Fprintf(&b, "\n  %s: %s", n.At.In(loc).Format("02.01"), n.Text)
	}
	return b.String()
}

func (w *Wellness) Context(ctx context.Context) string {
	var b strings.Builder
	loc := w.now().Location()
	var body bodySummary
	if w.read(ctx, "/body", nil, &body) == nil && body.Weight != nil {
		b.WriteString("- " + body.words(loc) + "\n")
	}
	today := w.today().Format(isoDay)
	var food nutritionSummary
	if w.read(ctx, "/nutrition/overview", url.Values{"from": {today}, "to": {today}}, &food) == nil && food.Targets.Values["kcal"] > 0 {
		fmt.Fprintf(&b, "- Цель дня: %s ккал, белок %s г, жиры %s г, углеводы %s г, клетчатка %s г.", figure(food.Targets.Values["kcal"]), figure(food.Targets.Values["protein"]),
			figure(food.Targets.Values["fat"]), figure(food.Targets.Values["carbs"]), figure(food.Targets.Values["fiber"]))
		if len(food.Days) > 0 {
			fmt.Fprintf(&b, " Сегодня записано: %s. %s", macros(food.Days[0].Total), leftText(food.Targets.Values["kcal"], food.Days[0].Total["kcal"]))
		} else {
			b.WriteString(" Сегодня еда не записана.")
		}
		b.WriteString("\n")
	}
	var sport sportSummary
	if w.read(ctx, "/sport/summary", nil, &sport) == nil && sport.Next != nil {
		fmt.Fprintf(&b, "- Следующая тренировка по программе: %s — %s.\n", dayWords(sport.Next.Date), sport.Next.Title)
	}
	if list, err := w.goals(ctx); err == nil {
		for _, g := range list {
			if g.Goal.Status == "active" {
				b.WriteString("- Цель " + shortID(g.ID) + ": " + g.words(loc) + "\n")
			}
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## Тело, питание и цели\n" + b.String()
}

func (s bodySummary) words(loc *time.Location) string {
	if s.Weight == nil {
		return "Веса в данных нет."
	}
	parts := []string{fmt.Sprintf("вес %s кг (%s)", figure(s.Weight.Value), s.Weight.At.In(loc).Format("02.01"))}
	if s.Fat != nil {
		parts = append(parts, fmt.Sprintf("жир %s%% (%s)", figure(s.Fat.Value), s.Fat.At.In(loc).Format("02.01")))
	}
	height := s.Profile.Height
	if s.Height != nil {
		height = s.Height.Value
	}
	if height > 0 {
		parts = append(parts, "рост "+figure(height)+" см")
	}
	if s.Profile.ExtraWater > 0 {
		parts = append(parts, "из веса "+figure(s.Profile.ExtraWater)+" кг — вода от креатина")
	}
	doubt := s.doubt(loc)
	if s.DryLean > 0 && doubt == "" {
		parts = append(parts, fmt.Sprintf("жира %s кг, без жира и лишней воды %s кг", figure(s.FatMass), figure(s.DryLean)))
	}
	if s.TDEE > 0 && doubt == "" {
		parts = append(parts, fmt.Sprintf("расход около %s ккал в день (расчёт)", figure(s.TDEE)))
	}
	if s.WeeklyTrend != nil && doubt == "" {
		parts = append(parts, fmt.Sprintf("за неделю %+.1f кг", *s.WeeklyTrend))
	}
	if s.RestingHR != nil {
		parts = append(parts, "пульс покоя "+figure(s.RestingHR.Value))
	}
	return "Тело: " + strings.Join(parts, ", ") + "." + doubt
}

const (
	waterSwing   = 3.0
	tissueInADay = 0.2
	doubtedMass  = " Прошлый вес %s кг (%s), разница %+.1f кг за %s: тело так быстро не меняется, это опечатка, другие весы или ошибка в одной из записей. Скажи ему об этом прямо и спроси, верно ли число; состав тела и расход по нему не считаются."
)

func daysSpan(n int) string {
	return strconv.Itoa(n) + " " + texts.Plural(n, "день", "дня", "дней")
}

func (s bodySummary) doubt(loc *time.Location) string {
	var before *measure
	for i, m := range s.History["weight"] {
		if m.At.Before(s.Weight.At) && (before == nil || m.At.After(before.At)) {
			before = &s.History["weight"][i]
		}
	}
	if before == nil {
		return ""
	}
	days := s.Weight.At.Sub(before.At).Hours() / 24
	change := s.Weight.Value - before.Value
	if math.Abs(change) <= waterSwing+tissueInADay*days {
		return ""
	}
	return fmt.Sprintf(doubtedMass, figure(before.Value), before.At.In(loc).Format("02.01"), change, daysSpan(int(math.Ceil(days))))
}

func macros(total map[string]float64) string {
	return fmt.Sprintf("%s ккал, белок %s г, жиры %s г, углеводы %s г, клетчатка %s г",
		figure(math.Round(total["kcal"])), figure(math.Round(total["protein"])), figure(math.Round(total["fat"])), figure(math.Round(total["carbs"])), figure(math.Round(total["fiber"])))
}

func (w *Wellness) Tools() *Static {
	s := NewStatic()
	w.addSport(s)
	w.addSleep(s)
	w.addNutrition(s)
	w.addMealsOfDay(s)
	w.addBody(s)
	w.addGoals(s)
	w.addCommon(s)
	return s
}

func (w *Wellness) addSport(s *Static) {
	s.Add("sport_overview",
		"Спорт целиком: программа по дням, следующая тренировка, тренировки за период с их числом и датами (записанные и видные только по браслету), последняя, выполнение круга программы по тренировкам (что не доделано, доделано потом, сверх), подходы за 7 дней против того, что требовал круг, балл за тренировки с раскладкой, состав последних и рабочие веса. Вопросы «сколько раз был», «когда тренировался», «что делал в прошлый раз» — сюда, как и совет о весах и упражнениях.",
		obj(map[string]any{
			"from": prop("string", "с какого дня считать тренировки: YYYY-MM-DD; пусто — 30 дней"),
			"to":   prop("string", "по какой день; пусто — сегодня"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in period
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			from, to, err := w.period(in.From, in.To, trainingPeriod)
			if err != nil {
				return "", err
			}
			return w.sportText(ctx, from, to)
		})

	exercise := obj(map[string]any{
		"name": prop("string", ""), "sets": prop("integer", ""), "reps": prop("string", "например 8–12"), "weight": prop("number", "кг"),
	}, "name")
	group := obj(map[string]any{
		"name": prop("string", "группа мышц"), "sets": prop("integer", "подходов"), "exercises": listOf(exercise, ""),
	}, "name", "sets")
	s.Add("set_program",
		"Сохранить программу тренировок целиком, когда Павел просит её сменить или поправить: она заменит текущую. Чтобы поправить часть, сначала возьми sport_overview и передай все дни вместе с изменением. Пропуски и тренировка другого дня — не повод: круг сам идёт от последней тренировки.",
		obj(map[string]any{
			"title": prop("string", "название программы"),
			"days": listOf(obj(map[string]any{
				"title":   prop("string", "например «Бицепс, квадрицепс»"),
				"weekday": prop("integer", "день недели 1–7, если программа по дням недели"),
				"groups":  listOf(group, ""),
			}, "title", "groups"), "дни по порядку"),
			"type":     enumProp([]string{"strength", "cardio", "mobility", "sport", "other"}, "тип нагрузки"),
			"subtype":  prop("string", "например «Гипертрофия»"),
			"mode":     enumProp([]string{"cycle", "weekdays"}, "cycle — дни идут по кругу, weekdays — закреплены за днями недели"),
			"weekdays": listOf(prop("integer", ""), "по каким дням недели тренироваться, 1–7; пусто — каждый день"),
		}, "title", "days"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Title    string           `json:"title"`
				Days     []map[string]any `json:"days"`
				Type     string           `json:"type"`
				Subtype  string           `json:"subtype"`
				Mode     string           `json:"mode"`
				Weekdays []int            `json:"weekdays"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			var sport sportSummary
			if err := w.read(ctx, "/sport/summary", nil, &sport); err != nil {
				return "", err
			}
			id := uuid.NewString()
			if sport.Program != nil {
				id = sport.Program.ID
			}
			if in.Weekdays == nil {
				in.Weekdays = []int{}
			}
			if _, err := w.write(ctx, http.MethodPut, "/records/program/"+id, map[string]any{"data": map[string]any{
				"title": in.Title, "type": in.Type, "subtype": in.Subtype, "active": true, "days": in.Days,
				"schedule": map[string]any{"mode": in.Mode, "weekdays": in.Weekdays},
			}}); err != nil {
				return "", err
			}
			from, to, err := w.period("", "", trainingPeriod)
			if err != nil {
				return "", err
			}
			return w.sportText(ctx, from, to)
		})
}

func groupWords(groups []tasksclient.PlannedGroup) string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		text := fmt.Sprintf("%s %d", g.Name, g.Sets)
		names := []string{}
		for _, e := range g.Exercises {
			names = append(names, e.Name)
		}
		if len(names) > 0 {
			text += " (" + strings.Join(names, ", ") + ")"
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func (w *Wellness) sportText(ctx context.Context, from, to time.Time) (string, error) {
	var sport sportSummary
	if err := w.read(ctx, "/sport/summary", nil, &sport); err != nil {
		return "", err
	}
	var b strings.Builder
	var program *cycleProgram
	if sport.Program == nil {
		b.WriteString("Программы нет.\n")
	} else {
		program = &cycleProgram{id: sport.Program.ID}
		if err := json.Unmarshal(sport.Program.Data, program); err != nil {
			return "", fmt.Errorf("программа: %w", err)
		}
		order := "дни по кругу"
		if program.Schedule.Mode == "weekdays" {
			order = "по дням недели"
		}
		fmt.Fprintf(&b, "Программа «%s», %s:\n", program.Title, order)
		for _, d := range program.Days {
			fmt.Fprintf(&b, "- %s: %s\n", d.Title, groupWords(d.Groups))
		}
	}
	if sport.Next != nil {
		fmt.Fprintf(&b, "Следующая: %s — %s\n", dayWords(sport.Next.Date), sport.Next.Title)
	}
	today := w.livedDay()
	weekStart := today.AddDate(0, 0, 1-weekLength)
	since := weekStart
	if from.Before(since) {
		since = from
	}
	log, err := w.trainings(ctx, since, today)
	if err != nil {
		return "", err
	}
	b.WriteString(log.report(from, to, today, w.now().Location()))
	weekly := len(log.trained(weekStart.Format(isoDay), today.Format(isoDay)))
	if program == nil {
		fmt.Fprintf(&b, "За 7 дней тренировок: %d.\n", weekly)
	} else {
		all := program.trainings(log, today.Format(isoDay))
		fmt.Fprintf(&b, "За 7 дней тренировок: %d.%s\n", weekly, cycleVolume(within(all, weekStart.Format(isoDay), today.Format(isoDay))))
		b.WriteString(cycleReport(within(all, from.Format(isoDay), to.Format(isoDay))))
		b.WriteString(program.score(log, all, w.gymTask(ctx), from, to, today))
	}
	history, err := w.workoutLines(ctx)
	if err != nil {
		return "", err
	}
	b.WriteString("История, с последней:\n" + history)
	if len(sport.Last) > 0 {
		b.WriteString("Рабочие веса:\n")
		for _, l := range sport.Last {
			if l.Weight > 0 {
				fmt.Fprintf(&b, "- %s (%s): %s, %s, %d подх.\n", l.Name, l.Group, dayWords(l.Date), forms.Figures(l.Weight, l.Reps), l.Sets)
			}
		}
	}
	return b.String(), nil
}

var workoutStatuses = map[string]string{"measured": "с браслета, что делал — не записано", "confirmed": "записано", "skipped": "не был"}

func (w *Wellness) workoutRows(ctx context.Context) ([]tasksclient.Record, error) {
	var rows []tasksclient.Record
	err := w.read(ctx, "/records/workout", url.Values{"limit": {strconv.Itoa(historyWorkouts)}}, &rows)
	return rows, err
}

func (w *Wellness) workoutLines(ctx context.Context) (string, error) {
	rows, err := w.workoutRows(ctx)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "тренировок ещё нет\n", nil
	}
	var b strings.Builder
	for _, r := range rows {
		if line := workoutLine(r, w.now().Location()); line != "" {
			b.WriteString("- " + line + "\n")
		}
	}
	return b.String(), nil
}

type recordedTraining struct {
	tasksclient.Workout
	Calories     int    `json:"calories"`
	AvgHeartRate int    `json:"avg_heart_rate"`
	Note         string `json:"note"`
}

func workoutLine(r tasksclient.Record, loc *time.Location) string {
	var done recordedTraining
	if json.Unmarshal(r.Data, &done) != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", shortID(r.ID), dayWords(r.Date))
	if done.StartedAt != nil {
		b.WriteString(" " + done.StartedAt.In(loc).Format("15:04"))
		if done.EndedAt != nil {
			b.WriteString("–" + done.EndedAt.In(loc).Format("15:04"))
		}
	}
	fmt.Fprintf(&b, " %s [%s]", done.Title, workoutStatuses[done.Status])
	parts, missed := []string{}, []string{}
	for _, g := range done.Groups {
		if g.Skipped {
			missed = append(missed, g.Name)
			continue
		}
		parts = append(parts, briefGroup(g))
	}
	if len(parts) > 0 {
		b.WriteString(": " + strings.Join(parts, " | "))
	}
	if len(missed) > 0 {
		b.WriteString(". Не делал: " + strings.Join(missed, ", "))
	}
	if done.Calories > 0 {
		fmt.Fprintf(&b, ". %d ккал", done.Calories)
	}
	if done.AvgHeartRate > 0 {
		fmt.Fprintf(&b, ", средний пульс %d", done.AvgHeartRate)
	}
	if done.Note != "" {
		b.WriteString(". " + done.Note)
	}
	return b.String()
}

func briefGroup(g tasksclient.DoneGroup) string {
	text := g.Name
	if g.Sets > 0 {
		text += " " + strconv.Itoa(g.Sets)
	}
	for _, e := range g.Exercises {
		text += "; " + e.Name
		if e.Sets > 0 {
			text += fmt.Sprintf(" %d подх.", e.Sets)
		}
		switch {
		case len(e.BySet) > 0:
			text += " (" + strings.Join(setRuns(e.BySet), ", ") + ")"
		case e.Weight > 0:
			text += " " + forms.Figures(e.Weight, e.Reps)
		}
	}
	return text
}

func (w *Wellness) latest(ctx context.Context) (string, error) {
	today := w.livedDay()
	log, err := w.trainings(ctx, today.AddDate(0, 0, 1-trainingPeriod), today)
	if err != nil {
		return "", err
	}
	if dates := log.trained("", today.Format(isoDay)); len(dates) > 0 {
		return log.line(dates[len(dates)-1], w.now().Location()), nil
	}
	rows, err := w.workoutRows(ctx)
	if r, ok := lastDone(rows); ok {
		return workoutLine(r, w.now().Location()), err
	}
	return "записанных нет", err
}

func (w *Wellness) standing(ctx context.Context) (string, string) {
	var sport sportSummary
	err := w.read(ctx, "/sport/summary", nil, &sport)
	var last string
	if err == nil {
		last, err = w.latest(ctx)
	}
	if err != nil {
		return "\nПоследнюю и следующую тренировку пересчитать не вышло: узнай их через sport_overview.", ""
	}
	next := "по программе не назначена"
	if sport.Next != nil {
		next = dayWords(sport.Next.Date) + " — " + sport.Next.Title
	}
	upcoming := ""
	if sport.Next != nil {
		upcoming = next
	}
	return "\nПосле этой правки (прочитанное раньше устарело): последняя тренировка — " + last + "\nСледующая по программе — " + next + ".", upcoming
}

func lastDone(rows []tasksclient.Record) (last tasksclient.Record, ok bool) {
	for _, r := range rows {
		var w tasksclient.Workout
		if json.Unmarshal(r.Data, &w) != nil || w.Status == tasksclient.WorkoutSkipped {
			continue
		}
		if !ok || r.Date > last.Date {
			last, ok = r, true
		}
	}
	return last, ok
}

var dishOrders = []string{"frequent", "calories", "density", "worst", "best", "protein", "fiber", "salt", "saturated", "sugar"}

func (w *Wellness) addNutrition(s *Static) {
	s.Add("nutrition_overview",
		"Питание за период: средние за полный день калории, БЖУ, клетчатка, витамины, минералы, соль, флавоноиды против нормы, чего не хватает и что выше нормы, что больше всего дало калорий, жиров, добавленного сахара, соли и белка, неполные дни отдельно, еда по дням со временем и номерами записей; order — ещё и блюда в этом порядке (worst — самые слабые по составу, calories — самые калорийные).",
		obj(map[string]any{
			"days":  prop("integer", "сколько дней до сегодня, по умолчанию 7"),
			"order": enumProp(dishOrders, "показать блюда в этом порядке"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Days  int    `json:"days"`
				Order string `json:"order"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return w.nutritionText(ctx, in.Days, in.Order)
		})

	s.Add("food_search",
		"Найти продукт в таблице составов USDA: id, название, насколько совпало и состав на 100 г. Только для вопроса о составе продукта; перед log_meal не вызывай, он ищет сам.",
		obj(map[string]any{"query": prop("string", "продукт по-русски или по-английски")}, "query"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			found, err := w.tasks.Foods(ctx, in.Query, 5)
			if err != nil {
				return "", err
			}
			if len(found) == 0 {
				return "В таблице такого нет.", nil
			}
			var b strings.Builder
			b.WriteString("Состав на 100 г (USDA):\n")
			for i, f := range found {
				fmt.Fprintf(&b, "- id %s «%s», совпадение %s: %s\n", f.ID, f.Name, figure(f.Match), macros(f.Per100))
				if i == 0 {
					micro := []string{}
					for _, key := range []string{"alcohol", "salt", "added_sugar", "saturated", "omega3", "potassium", "calcium", "magnesium", "iron", "zinc", "vitamin_a", "vitamin_c", "vitamin_d", "vitamin_b12", "vitamin_b9", "flavonoids", "carotenoids"} {
						if v, ok := f.Per100[key]; ok {
							micro = append(micro, key+" "+figure(v))
						}
					}
					b.WriteString("  подробно: " + strings.Join(micro, ", ") + "\n")
				}
			}
			return b.String(), nil
		})
}

func (w *Wellness) nutritionText(ctx context.Context, days int, order string) (string, error) {
	if days <= 0 {
		days = 7
	}
	today := w.today()
	from, to := today.AddDate(0, 0, 1-min(days, 180)).Format("2006-01-02"), today.Format("2006-01-02")
	var o nutritionSummary
	if err := w.read(ctx, "/nutrition/overview", url.Values{"from": {from}, "to": {to}}, &o); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Питание с %s по %s, дней с записями: %d из %d.\n", o.From, o.To, max(o.LoggedDays, len(o.Days)), min(days, 180))
	fmt.Fprintf(&b, "Цель дня: %s.", macros(o.Targets.Values))
	if o.Targets.Deficit > 0 {
		fmt.Fprintf(&b, " Дефицит %s ккал под цель по жиру.", figure(o.Targets.Deficit))
	}
	b.WriteString("\n")
	if o.LoggedDays == 0 {
		b.WriteString("Еда за этот период не записана, оценивать нечего.\n")
	} else {
		if text := scoreText(o.Score, o.Parts); text != "" {
			b.WriteString("Оценка рациона: " + text + ".\n")
			for _, d := range o.Days {
				if text := scoreText(d.Score, d.Parts); text != "" {
					b.WriteString("- " + dayWords(d.Date) + ": " + text + "\n")
				}
			}
		} else if o.ScoreNote != "" {
			fmt.Fprintf(&b, "Оценка рациона: %s.\n", o.ScoreNote)
		}
		averaged, partial := partialDays(o.Days, today.Format("2006-01-02"))
		b.WriteString(partial)
		b.WriteString(averaged)
		for _, n := range o.Nutrients {
			line := fmt.Sprintf("- %s: %s %s", n.Title, figure(n.Average), n.Unit)
			if n.Target > 0 {
				line += " (" + figure(n.Target) + ")"
			}
			if word := nutrientStatus[n.Status]; word != "" {
				line += ", " + word
			}
			if n.Known < 0.7 {
				line += fmt.Sprintf(", известно только для %d%% еды", int(math.Round(n.Known*100)))
			}
			b.WriteString(line + "\n")
		}
		if len(o.Findings) > 0 {
			b.WriteString("Главное:\n")
			for _, f := range o.Findings {
				b.WriteString("- " + f.Text + "\n")
			}
		}
	}
	meals, err := w.mealLines(ctx, from, to)
	if err != nil {
		return "", err
	}
	b.WriteString(meals)
	if order != "" {
		dishes, err := w.tasks.Dishes(ctx, order, dishesListed)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "Блюда в порядке %s:\n", order)
		for _, d := range dishes {
			fmt.Fprintf(&b, "- %s: %s\n", d.Title, macros(d.Total))
		}
	}
	return b.String(), nil
}

const (
	overDays    = "В среднем за день с записями (норма):\n"
	overFull    = "В среднем за полный день (норма):\n"
	overPartial = "Полных дней нет: средние ниже посчитаны по неполным и суточным рационом не являются (норма):\n"
)

func partialDays(days []dayFood, today string) (header, list string) {
	var partial []string
	for _, d := range days {
		if !d.Partial {
			continue
		}
		why := "записано мало"
		if d.Date == today {
			why = "день ещё идёт"
		}
		partial = append(partial, fmt.Sprintf("%s — %s ккал, %s", dayWords(d.Date), figure(math.Round(d.Total["kcal"])), why))
	}
	switch {
	case len(partial) == 0:
		return overDays, ""
	case len(partial) == len(days):
		return overPartial, "Неполные дни: " + strings.Join(partial, "; ") + ".\n"
	}
	return overFull, "Неполные дни в средние ниже уже не вошли, поправку на них делать не надо: " + strings.Join(partial, "; ") + ".\n"
}

var nutrientStatus = map[string]string{"low": "мало", "bit_low": "чуть меньше нормы", "high": "много", "ok": ""}

func (w *Wellness) mealLines(ctx context.Context, from, to string) (string, error) {
	var rows []tasksclient.Record
	if err := w.read(ctx, "/records/meal", url.Values{"from": {from}, "to": {to}, "limit": {strconv.Itoa(periodMeals)}}, &rows); err != nil || len(rows) == 0 {
		return "", err
	}
	var b strings.Builder
	var eaten []datedFood
	b.WriteString("Записанная еда, с последней:\n")
	loc := w.now().Location()
	for i, r := range rows {
		var m tasksclient.Meal
		if json.Unmarshal(r.Data, &m) != nil {
			continue
		}
		for _, it := range m.Items {
			eaten = append(eaten, datedFood{date: r.Date, FoodItem: it})
		}
		if i >= historyMeals {
			continue
		}
		fmt.Fprintf(&b, "- %s %s", shortID(r.ID), dayWords(r.Date))
		if r.At != nil {
			b.WriteString(" " + r.At.In(loc).Format("15:04"))
		}
		items := []string{}
		for _, it := range m.Items {
			items = append(items, fmt.Sprintf("%s %s г", it.Name, figure(it.Grams)))
		}
		fmt.Fprintf(&b, " %s (%s): %s\n", m.Title, strings.Join(items, ", "), macros(m.Total))
	}
	return biggestSources(eaten) + b.String(), nil
}

type datedFood struct {
	date string
	tasksclient.FoodItem
}

const (
	sourcesShown = 3
	sourceLeast  = 0.05
)

var sourcedNutrients = []struct{ key, title, unit string }{
	{"kcal", "калории", "ккал"},
	{"fat", "жиры", "г"},
	{"added_sugar", "добавленный сахар", "г"},
	{"salt", "соль", "г"},
	{"protein", "белок", "г"},
}

func biggestSources(eaten []datedFood) string {
	var b strings.Builder
	for _, n := range sourcedNutrients {
		most := slices.DeleteFunc(slices.Clone(eaten), func(f datedFood) bool { return f.Nutrients[n.key] < sourceLeast })
		if len(most) == 0 {
			continue
		}
		slices.SortStableFunc(most, func(x, y datedFood) int { return cmp.Compare(y.Nutrients[n.key], x.Nutrients[n.key]) })
		var named []string
		for _, f := range most[:min(len(most), sourcesShown)] {
			named = append(named, fmt.Sprintf("%s, %s — %s %s", f.Name, dayWords(f.date), figure(math.Round(f.Nutrients[n.key]*10)/10), n.unit))
		}
		fmt.Fprintf(&b, "- %s: %s\n", n.title, strings.Join(named, "; "))
	}
	if b.Len() == 0 {
		return ""
	}
	return "Откуда перебор — что больше всего дало за период (по записям, где это число есть):\n" + b.String()
}

func (w *Wellness) addBody(s *Static) {
	s.Add("body_overview",
		"Тело: вес, жир, рост, пульс покоя с датами и историей, состав тела, расход калорий, динамика за неделю. Про сон по ночам — sleep_overview, про тренировки — sport_overview.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			var body bodySummary
			if err := w.read(ctx, "/body", nil, &body); err != nil {
				return "", err
			}
			loc := w.now().Location()
			var b strings.Builder
			b.WriteString(body.words(loc) + "\n")
			for _, h := range []struct{ key, title string }{{"weight", "Вес по дням, кг"}, {"fat", "Жир по дням, %"}} {
				points := body.History[h.key]
				if len(points) == 0 {
					continue
				}
				list := []string{}
				for _, p := range points[max(0, len(points)-historyWorkouts):] {
					list = append(list, p.At.In(loc).Format("02.01 15:04")+" — "+figure(p.Value))
				}
				b.WriteString(h.title + ": " + strings.Join(list, "; ") + "\n")
			}
			var lacks []string
			if body.Height == nil && body.Profile.Height == 0 {
				lacks = append(lacks, "рост")
			}
			if body.Profile.BirthDate == "" {
				lacks = append(lacks, "дата рождения")
			}
			if len(lacks) > 0 {
				b.WriteString("Неизвестно: " + strings.Join(lacks, ", ") + ".\n")
			}
			b.WriteString(w.sleepBrief(ctx))
			return b.String(), nil
		})

	s.Add("log_body",
		"Записать вес, процент жира или пульс покоя, которые назвал Павел. Повторный вызов за тот же день исправляет записанное с его слов («перепутал», «на самом деле») — прежнее значение заменится.",
		obj(map[string]any{
			"weight": prop("number", "кг"), "fat": prop("number", "процент жира"), "resting_hr": prop("integer", "пульс покоя"),
			"estimate": prop("boolean", "значение на глаз, не измерено"),
			"again":    prop("boolean", "это второе измерение за день, прежнее тоже верно"),
			"date":     prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»"), "time": prop("string", "HH:MM; пусто — сейчас"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Weight    float64 `json:"weight"`
				Fat       float64 `json:"fat"`
				RestingHR int     `json:"resting_hr"`
				Estimate  bool    `json:"estimate"`
				Again     bool    `json:"again"`
				Date      string  `json:"date"`
				Time      string  `json:"time"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			at, day := w.now(), w.today().Format(isoDay)
			if strings.TrimSpace(in.Date) != "" || strings.TrimSpace(in.Time) != "" {
				scope := Scope{Now: w.now, Today: day}
				moment, err := scope.moment(in.Date, firstText(in.Time, "12:00"))
				if err != nil {
					return "", err
				}
				if day, err = scope.pastDay(in.Date); err != nil {
					return "", err
				}
				at = *moment
			}
			told := toldMeasure{day: day, at: at, timed: strings.TrimSpace(in.Time) != "", again: in.Again, estimate: in.Estimate,
				values: map[string]float64{"weight": in.Weight, "fat": in.Fat, "resting_hr": float64(in.RestingHR)}}
			done, err := w.keepMeasure(ctx, told)
			if err != nil {
				return "", err
			}
			var body bodySummary
			if err := w.read(ctx, "/body", nil, &body); err != nil {
				return "", err
			}
			return done + body.words(w.now().Location()), nil
		})

	profileKeys := []string{"sex", "birth_date", "height", "activity", "extra_water", "note"}
	s.Add("set_profile",
		"Сохранить постоянные данные о теле: рост, дата рождения, пол, уровень активности, вода от креатина. Передавай только то, что меняется.",
		obj(map[string]any{
			"sex": enumProp([]string{"male", "female"}, ""), "birth_date": prop("string", "YYYY-MM-DD"), "height": prop("number", "рост, см"),
			"activity":    prop("number", "множитель расхода 1.2–1.9"),
			"extra_water": prop("number", "лишняя вода в весе, кг, например от креатина"), "note": prop("string", ""),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			patch, err := patchArgs(args, profileKeys)
			if err != nil {
				return "", err
			}
			if len(patch) == 0 {
				return "", fmt.Errorf("нечего менять")
			}
			var body struct {
				Profile map[string]any `json:"profile"`
			}
			if err := w.read(ctx, "/body", nil, &body); err != nil {
				return "", err
			}
			if body.Profile == nil {
				body.Profile = map[string]any{}
			}
			for k, v := range patch {
				body.Profile[k] = v
			}
			if _, err := w.write(ctx, http.MethodPost, "/records/profile", map[string]any{"data": body.Profile}); err != nil {
				return "", err
			}
			return "Сохранено.", nil
		})
}

func firstText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (w *Wellness) addGoals(s *Static) {
	s.Add("list_goals", "Все цели Павла с записями о ходе: и активные, и закрытые. Отсюда бери номер цели перед save_goal.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			list, err := w.goals(ctx)
			if err != nil {
				return "", err
			}
			if len(list) == 0 {
				return "Целей нет.", nil
			}
			var b strings.Builder
			for _, g := range list {
				fmt.Fprintf(&b, "- %s [%s] %s\n", shortID(g.ID), g.Goal.Status, g.words(w.now().Location()))
			}
			return b.String(), nil
		})

	s.Add("save_goal",
		"Записать цель или что изменилось по ней, Павел видит записи во вкладке «Цели». Новая цель — без goal; goal — только номер цели о том же самом, чужую цель новой не переписывай. Договорились о чём-то важном для цели, изменился подход или результат — добавь note к существующей.",
		obj(map[string]any{
			"goal":     prop("string", "номер цели, если она уже есть"),
			"title":    prop("string", "коротко: «Снизить жир до 10%»"),
			"area":     enumProp([]string{"body", "sport", "nutrition", "day", "work", "other"}, ""),
			"metric":   prop("string", "чем мерить само: body.weight, body.fat, sport.workouts_week или nutrition.<protein, kcal, fiber, salt…>"),
			"unit":     prop("string", "единица"),
			"start":    prop("number", "с чего начинаем"),
			"target":   prop("number", "к чему идём"),
			"deadline": prop("string", "YYYY-MM-DD, если назвал"),
			"status":   enumProp([]string{"active", "done", "dropped"}, ""),
			"details":  prop("string", "условия и как достигаем"),
			"note":     prop("string", "запись в ход цели: что решили или что изменилось"),
			"value":    prop("number", "значение на сейчас, если известно"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) { return w.saveGoal(ctx, args) })
}

func (w *Wellness) saveGoal(ctx context.Context, args json.RawMessage) (string, error) {
	var in struct {
		Goal  string   `json:"goal"`
		Note  string   `json:"note"`
		Value *float64 `json:"value"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return "", err
	}
	patch, err := patchArgs(args, []string{"title", "area", "metric", "unit", "start", "target", "deadline", "status", "details"})
	if err != nil {
		return "", err
	}
	list, err := w.goals(ctx)
	if err != nil {
		return "", err
	}
	existing, err := namedGoal(list, in.Goal, patch)
	if err != nil {
		return "", err
	}
	id, date, data := uuid.NewString(), w.today().Format(isoDay), map[string]any{"author": authorBot, "log": []any{}}
	if existing != nil {
		id, date, data = existing.ID, cmp.Or(existing.Date, date), map[string]any{}
		if err := json.Unmarshal(existing.Data, &data); err != nil {
			return "", fmt.Errorf("цель: %w", err)
		}
	}
	for k, v := range patch {
		data[k] = v
	}
	if in.Value != nil {
		data["current"] = *in.Value
	}
	if note := strings.TrimSpace(in.Note); note != "" {
		entries, _ := data["log"].([]any)
		data["log"] = append(entries, goalNote{At: w.now().UTC(), Text: note, Value: in.Value, By: authorBot})
	}
	saved, err := w.write(ctx, http.MethodPut, "/records/goal/"+id, map[string]any{"date": date, "data": data})
	if err != nil {
		return "", err
	}
	var now goal
	if err := json.Unmarshal(saved.Data, &now); err != nil {
		return "", err
	}
	out := "Записано во вкладку «Цели»: " + shortID(id) + " " + goalView{Goal: now}.words(w.now().Location())
	if existing != nil {
		var was goal
		if json.Unmarshal(existing.Data, &was) == nil && was.headline() != now.headline() {
			out += "\nБыло: " + was.headline() + ". Стало: " + now.headline() + "."
		}
	}
	return out + otherGoals(list, id), nil
}

func (w *Wellness) addCommon(s *Static) {
	s.Add("delete_record",
		"Удалить запись о тренировке, весе или цели по её номеру. Только лишнюю или ошибочную. Еду удаляет edit_meal.",
		obj(map[string]any{
			"kind":   enumProp([]string{tasksclient.RecordWorkout, tasksclient.RecordBody, "goal"}, ""),
			"record": prop("string", "номер записи, например #1a2b3c4d"),
		}, "kind", "record"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Kind   string `json:"kind"`
				Record string `json:"record"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			r, err := findRecord(ctx, w.tasks, in.Kind, in.Record, w.now())
			if err != nil {
				return "", err
			}
			if err := w.tasks.DeleteRecord(ctx, in.Kind, r.ID); err != nil {
				return "", err
			}
			if in.Kind != tasksclient.RecordWorkout {
				return "Удалено: " + shortID(r.ID), nil
			}
			standing, _ := w.standing(ctx)
			return "Удалено: " + shortID(r.ID) + standing, nil
		})

	s.Add("switch_section",
		"Включить или выключить раздел приложения задач или его часть. Без аргументов — список разделов и что включено.",
		obj(map[string]any{"section": prop("string", "ключ раздела, например sport.survey"), "on": prop("boolean", "")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Section string `json:"section"`
				On      bool   `json:"on"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Section != "" {
				if _, err := w.c.do(ctx, http.MethodPut, "/api/v1/features/"+url.PathEscape(in.Section), map[string]any{"on": in.On}); err != nil {
					return "", err
				}
			}
			var list []struct {
				Key   string `json:"key"`
				Title string `json:"title"`
				About string `json:"about"`
				On    bool   `json:"on"`
			}
			if err := w.read(ctx, "/features", nil, &list); err != nil {
				return "", err
			}
			var b strings.Builder
			for _, f := range list {
				state := "выключен"
				if f.On {
					state = "включён"
				}
				fmt.Fprintf(&b, "- %s «%s» %s: %s\n", f.Key, f.Title, state, f.About)
			}
			return b.String(), nil
		})
}
