package logic

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type DayClass string

const (
	ClassProductive  DayClass = "productive"
	ClassSport       DayClass = "sport"
	ClassDistraction DayClass = "distraction"
	ClassNeutral     DayClass = "neutral"
	ClassAway        DayClass = "away"
	ClassUnknown     DayClass = "unknown"
)

const (
	DefaultTargetProductiveMinutes = 360
	DefaultDayReportMinute         = 1320

	minuteClassThreshold = 30 * time.Second
	focusBridgeMinutes   = 2
	laptopCoverageGap    = 5 * time.Minute
	fullFocusMinutes     = 90
	fullSportMinutes     = 60
	freePickups          = 50
	pickupsToFullPenalty = 100
	scoreCoverage        = 60

	weightVolume  = 4.5
	weightFocus   = 1.5
	weightBalance = 2.0
	weightSport   = 1.0
	weightPlan    = 1.0
	pickupPenalty = 0.5

	sourcePhone    = "телефон"
	sourceLaptop   = "ноутбук"
	sourcePomodoro = "помидоры"
	sourceFact     = "по факту"
)

var dayClasses = []DayClass{ClassProductive, ClassSport, ClassDistraction, ClassNeutral, ClassAway, ClassUnknown}

var classTitles = map[DayClass]string{
	ClassProductive:  "полезное время",
	ClassSport:       "спорт",
	ClassDistraction: "отвлечения",
	ClassNeutral:     "прочее",
	ClassAway:        "не за экраном",
	ClassUnknown:     "без данных",
}

var classPriority = map[DayClass]int{
	ClassUnknown:     0,
	ClassAway:        1,
	ClassNeutral:     2,
	ClassSport:       3,
	ClassProductive:  4,
	ClassDistraction: 5,
}

var sportWords = []string{
	"зал", "трениров", "спорт", "фитнес", "пробежк", "бег ", "йог", "плаван", "бассейн", "зарядк",
	"турник", "растяжк", "кардио", "велотрен", "gym", "workout", "fitness", "running", "yoga", "swim",
}

var logisticsWords = []string{"сбор", "дорог", "путь", "поездк", "доехать", "обратно", "commute", "travel"}

var skippedStatuses = map[string]bool{"skipped": true, "missed": true, "rescheduled": true}

var droppedStatuses = map[string]bool{"skipped": true, "rescheduled": true}

var weekdayShort = map[time.Weekday]string{
	time.Monday: "пн", time.Tuesday: "вт", time.Wednesday: "ср", time.Thursday: "чт",
	time.Friday: "пт", time.Saturday: "сб", time.Sunday: "вс",
}

func ClassTitle(c DayClass) string {
	return classTitles[c]
}

func IsSportTitle(title string) bool {
	t := " " + strings.ToLower(strings.TrimSpace(title)) + " "
	for _, w := range logisticsWords {
		if strings.Contains(t, w) {
			return false
		}
	}
	for _, w := range sportWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

type FocusSession struct {
	Title string    `json:"title"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func FocusSessionSpan(kind, title string, started time.Time, ended *time.Time, pausedSeconds int, focusSeconds *int, now time.Time) (FocusSession, bool) {
	if kind != "focus" {
		return FocusSession{}, false
	}
	end := now
	if ended != nil {
		end = *ended
	}
	if !end.After(started) {
		return FocusSession{}, false
	}
	span := end.Sub(started)
	effective := span - time.Duration(pausedSeconds)*time.Second
	if focusSeconds != nil {
		effective = time.Duration(*focusSeconds) * time.Second
	}
	if effective > span {
		effective = span
	}
	if effective <= 0 {
		return FocusSession{}, false
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "фокус"
	}
	return FocusSession{Title: title, Start: started, End: started.Add(effective)}, true
}

type DayReportInput struct {
	Date          string
	Location      *time.Location
	From          time.Time
	To            time.Time
	TargetMinutes int
	Tasks         []models.DayTask
	TasksOK       bool
	Pomodoro      *models.PomodoroSummary
	Sessions      []FocusSession
	SessionsOK    bool
	Laptop        *LaptopReport
	Phone         *PhoneTimeline
	PhoneSummary  *PhoneDaySummary
	Health        []HealthSession
	HealthOK      bool
	// Events is the timed-event plan of the date with what actually happened (confirmed starts,
	// band workouts, declined starts). When it has events, offline events are placed by their
	// realized times instead of the plan.
	Events *EventDay
	// Why the services did not answer, in a few words ("отвечает 502"), for the "Нет данных" line.
	TasksErr    string
	PomodoroErr string
	SessionsErr string
	LaptopErr   string
	// When phone events and band records last reached the bot (any day), so a stalled sync is
	// named with its time instead of looking like an empty day.
	PhoneLastSeen *time.Time
	BandLastSeen  *time.Time
	// PhoneApp is the last heartbeat of the phone app, so missing data is explained by a lost
	// permission or a silent app; PhoneAppSilent is how long without a heartbeat counts as silent.
	PhoneApp       *PhoneAppState
	PhoneAppSilent time.Duration

	Wake        DayWake
	PlannedWake time.Time
	PlannedEnd  time.Time
	LastWorkout *time.Time
	Food        *FoodLine
	Study       *StudyLine
	History     []DayReport
}

type StudyLine struct {
	Minutes    int      `json:"minutes"`
	Answers    int      `json:"answers"`
	Lessons    []string `json:"lessons,omitempty"`
	CardsLeft  int      `json:"cards_left"`
	WeekDays   int      `json:"week_days"`
	WeekGoal   int      `json:"week_goal"`
	WeekStreak int      `json:"week_streak"`
}

type FoodLine struct {
	Meals       int `json:"meals"`
	Kcal        int `json:"kcal"`
	KcalGoal    int `json:"kcal_goal,omitempty"`
	Protein     int `json:"protein"`
	ProteinGoal int `json:"protein_goal,omitempty"`
}

type PhoneDaySummary struct {
	At                time.Time       `json:"at"`
	ForegroundSeconds int             `json:"foreground_seconds"`
	Unlocks           int             `json:"unlocks"`
	Apps              []PhoneAppTotal `json:"apps"`
}

func (s PhoneDaySummary) TotalSeconds() int {
	sum := 0
	for _, a := range s.Apps {
		sum += a.Seconds
	}
	return max(sum, s.ForegroundSeconds)
}

type ClassTotal struct {
	Class   DayClass `json:"class"`
	Title   string   `json:"title"`
	Minutes int      `json:"minutes"`
	Percent int      `json:"percent"`
}

type FocusStretch struct {
	Minutes int    `json:"minutes"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
}

type PlanStats struct {
	Percent         *int    `json:"percent"`
	PomodoroCredit  float64 `json:"pomodoro_credit"`
	PomodoroTotal   int     `json:"pomodoro_total"`
	EffortDone      int     `json:"effort_done"`
	EffortTotal     int     `json:"effort_total"`
	LargestLeftover string  `json:"largest_leftover,omitempty"`
}

type ScorePart struct {
	Key    string  `json:"key"`
	Title  string  `json:"title"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	Detail string  `json:"detail"`
}

type ActivityLine struct {
	Name    string   `json:"name"`
	Source  string   `json:"source"`
	Class   DayClass `json:"class"`
	Minutes int      `json:"minutes"`
}

type HourPart struct {
	Class   DayClass `json:"class"`
	Minutes int      `json:"minutes"`
	Top     string   `json:"top,omitempty"`
}

type HourLine struct {
	From  string     `json:"from"`
	To    string     `json:"to"`
	Parts []HourPart `json:"parts"`
}

type TitleLine struct {
	Title   string `json:"title"`
	Channel string `json:"channel,omitempty"`
	Minutes int    `json:"minutes"`
	Source  string `json:"source"`
	At      string `json:"at,omitempty"`
}

type NamedMinutes struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Minutes int    `json:"minutes"`
}

type SourceStatus struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Note string `json:"note,omitempty"`
}

type DayReport struct {
	Date                string         `json:"date"`
	Weekday             string         `json:"weekday"`
	From                string         `json:"from"`
	To                  string         `json:"to"`
	WindowMinutes       int            `json:"window_minutes"`
	TargetMinutes       int            `json:"target_minutes"`
	Classes             []ClassTotal   `json:"classes"`
	ProductiveMinutes   int            `json:"productive_minutes"`
	SportMinutes        int            `json:"sport_minutes"`
	DistractionMinutes  int            `json:"distraction_minutes"`
	NeutralMinutes      int            `json:"neutral_minutes"`
	AwayMinutes         int            `json:"away_minutes"`
	UnknownMinutes      int            `json:"unknown_minutes"`
	UnplacedProductive  int            `json:"unplaced_productive_minutes"`
	UnplacedDistraction int            `json:"unplaced_distraction_minutes"`
	UnplacedPhone       int            `json:"unplaced_phone_minutes"`
	UnplacedPhoneDistr  int            `json:"unplaced_phone_distraction_minutes"`
	LaptopByHours       bool           `json:"laptop_by_hours"`
	PhoneMeasured       bool           `json:"phone_measured"`
	PhoneSummaryAt      string         `json:"phone_summary_at,omitempty"`
	CoveragePercent     int            `json:"coverage_percent"`
	Preliminary         bool           `json:"preliminary"`
	FocusMinutes        int            `json:"focus_minutes"`
	LaptopUsefulMinutes int            `json:"laptop_useful_minutes"`
	LongestFocus        FocusStretch   `json:"longest_focus"`
	Pickups             *int           `json:"pickups"`
	PhoneScreenMinutes  *int           `json:"phone_screen_minutes"`
	PhoneDataUntil      string         `json:"phone_data_until,omitempty"`
	Plan                PlanStats      `json:"plan"`
	Efforts             []EffortLine   `json:"efforts"`
	WorkFrom            string         `json:"work_from,omitempty"`
	WorkTo              string         `json:"work_to,omitempty"`
	Wake                string         `json:"wake,omitempty"`
	WakeSource          string         `json:"wake_source,omitempty"`
	Food                *FoodLine      `json:"food,omitempty"`
	Study               *StudyLine     `json:"study,omitempty"`
	Score               *float64       `json:"score,omitempty"`
	ScoreParts          []ScorePart    `json:"score_parts"`
	Activities          []ActivityLine `json:"activities"`
	TopDistractions     []NamedMinutes `json:"top_distractions"`
	Hours               []HourLine     `json:"hours"`
	YouTube             []TitleLine    `json:"youtube"`
	Games               []NamedMinutes `json:"games"`
	Social              []NamedMinutes `json:"social"`
	Sleep               *SleepLine     `json:"sleep,omitempty"`
	Workouts            []WorkoutLine  `json:"workouts"`
	Events              []EventLine    `json:"events"`
	Sources             []SourceStatus `json:"sources"`
	// PhoneApp names problems of the phone app itself (lost permissions, silent, turned off).
	PhoneApp string      `json:"phone_app,omitempty"`
	Blind    []BlindLine `json:"blind"`
	Review   DayReview   `json:"review"`

	wakeLate time.Duration
	measured bool
}

func (r DayReport) Missing() []SourceStatus {
	var out []SourceStatus
	for _, s := range r.Sources {
		if !s.OK {
			out = append(out, s)
		}
	}
	return out
}

type plannedEvent struct {
	Title  string
	Start  time.Time
	End    time.Time
	Sport  bool
	Source string
}

func (ev plannedEvent) class() DayClass {
	if ev.Sport {
		return ClassSport
	}
	return ClassNeutral
}

func BuildDayReport(in DayReportInput) DayReport {
	loc := in.Location
	if loc == nil {
		loc = time.UTC
	}
	target := in.TargetMinutes
	if target <= 0 {
		target = DefaultTargetProductiveMinutes
	}
	window := 0
	if in.To.After(in.From) {
		window = int(in.To.Sub(in.From) / time.Minute)
	}
	r := DayReport{
		Date:            in.Date,
		Weekday:         weekdayShort[in.From.In(loc).Weekday()],
		From:            in.From.In(loc).Format("15:04"),
		To:              in.To.In(loc).Format("15:04"),
		WindowMinutes:   window,
		TargetMinutes:   target,
		Classes:         []ClassTotal{},
		ScoreParts:      []ScorePart{},
		Activities:      []ActivityLine{},
		TopDistractions: []NamedMinutes{},
		Hours:           []HourLine{},
		YouTube:         []TitleLine{},
		Games:           []NamedMinutes{},
		Social:          []NamedMinutes{},
		Workouts:        []WorkoutLine{},
		Events:          []EventLine{},
	}

	grid := newMinuteGrid(in.From, window, loc)
	laptopRecorded := in.Laptop != nil && in.Laptop.Recorded()
	var covered []LaptopSpan
	if laptopRecorded {
		covered = laptopCoverage(in.Laptop.Timeline)
	}
	focusSeconds := 0
	for _, s := range in.Sessions {
		focusSeconds += int(s.End.Sub(s.Start) / time.Second)
		for _, part := range outsideSpans(s.Start, s.End, covered) {
			grid.add(part.Start, part.End, ClassProductive, s.Title)
		}
	}
	r.FocusMinutes = focusSeconds / 60
	if in.Phone != nil {
		for _, iv := range in.Phone.Apps {
			grid.add(iv.Start, iv.End, phoneAppClass(iv.Category), iv.Label)
		}
	}
	if laptopRecorded {
		r.LaptopByHours = placeLaptopTimeline(grid, *in.Laptop)
	}
	if night := NightSleep(in.Health, in.Date, loc); night != nil {
		r.Sleep = sleepLine(*night, loc)
		grid.add(night.Start, night.End, ClassNeutral, "Сон")
	}
	workouts := Workouts(in.Health, localMidnight(in.Date, in.From, loc), in.To)
	for _, w := range workouts {
		r.Workouts = append(r.Workouts, workoutLine(w, loc))
		grid.add(w.Start, w.End, ClassSport, "Тренировка: "+ExerciseTitle(w.Exercise))
	}
	workoutOutsideSeconds := workoutSecondsBefore(workouts, in.From)
	cover := coverageOf(in, laptopRecorded)
	events, eventLines := reportEvents(in, loc)
	r.Events = eventLines
	for _, ev := range events {
		grid.add(ev.Start, ev.End, ev.class(), ev.Title)
	}

	classes := grid.resolve()
	cover.settle(classes, in.From)
	counts := map[DayClass]int{}
	for _, c := range classes {
		counts[c]++
	}
	useSummary := phoneSummaryUsable(in)
	phoneExtra := phoneSummaryExtra(in, useSummary)
	extraDistraction, extraNeutral := splitPhoneSeconds(phoneExtra)
	r.UnplacedPhoneDistr = moveMinutes(counts, ClassDistraction, roundMinutes(extraDistraction), ClassUnknown, ClassAway, ClassNeutral)
	if laptopRecorded {
		r.LaptopUsefulMinutes = in.Laptop.UsefulSeconds() / 60
		if !r.LaptopByHours {
			r.UnplacedProductive = moveMinutes(counts, ClassProductive, r.LaptopUsefulMinutes-counts[ClassProductive], ClassUnknown, ClassAway)
			distraction, neutral := laptopClassMinutes(*in.Laptop)
			r.UnplacedDistraction = moveMinutes(counts, ClassDistraction, distraction, ClassUnknown, ClassAway, ClassNeutral)
			moveMinutes(counts, ClassNeutral, neutral, ClassUnknown, ClassAway)
		}
	}
	r.UnplacedPhone = r.UnplacedPhoneDistr + moveMinutes(counts, ClassNeutral, roundMinutes(extraNeutral), ClassUnknown, ClassAway)
	r.ProductiveMinutes = counts[ClassProductive]
	r.SportMinutes = counts[ClassSport] + workoutOutsideSeconds/60
	r.DistractionMinutes = counts[ClassDistraction]
	r.NeutralMinutes = counts[ClassNeutral]
	r.AwayMinutes = counts[ClassAway]
	r.UnknownMinutes = counts[ClassUnknown]
	for _, c := range dayClasses {
		r.Classes = append(r.Classes, ClassTotal{Class: c, Title: classTitles[c], Minutes: counts[c], Percent: percentOf(counts[c], window)})
	}

	r.LongestFocus = longestFocus(classes, in.From, loc)
	r.WorkFrom, r.WorkTo = workEdges(classes, in.From, loc)
	phoneTimeline := in.Phone != nil && in.Phone.Events > 0
	r.PhoneMeasured = useSummary || (phoneTimeline && float64(cover.phoneMinutes(in.From, window)) >= phoneMeasuredShare*float64(window))
	if phoneTimeline || useSummary {
		pickups, screen := 0, 0
		if phoneTimeline {
			pickups = in.Phone.Pickups()
			screen = in.Phone.ScreenOnSeconds / 60
			if in.Phone.LastEventAt != nil {
				r.PhoneDataUntil = in.Phone.LastEventAt.In(loc).Format("15:04")
			}
		}
		if useSummary {
			pickups = max(pickups, in.PhoneSummary.Unlocks)
			screen = max(screen, in.PhoneSummary.TotalSeconds()/60)
			r.PhoneSummaryAt = in.PhoneSummary.At.In(loc).Format("15:04")
		}
		r.Pickups = &pickups
		r.PhoneScreenMinutes = &screen
	}
	if window > 0 {
		r.CoveragePercent = percentOf(window-r.UnknownMinutes, window)
	}
	r.measured = laptopRecorded
	r.Preliminary = window == 0 || !laptopRecorded || !r.PhoneMeasured || r.CoveragePercent < scoreCoverage
	r.Efforts = effortLines(in.Tasks, in.Laptop)
	r.Plan = planStats(r.Efforts, in.Pomodoro)
	if !r.Preliminary {
		parts, score := scoreDay(r)
		r.ScoreParts, r.Score = parts, &score
	}
	r.Food, r.Study = in.Food, in.Study
	if !in.Wake.At.IsZero() && in.Wake.Source != WakeByPlan {
		r.Wake, r.WakeSource = in.Wake.At.In(loc).Format("15:04"), in.Wake.Source
		if !in.PlannedWake.IsZero() && (in.Wake.Source == WakeBySleep || cover.phoneSees(in.Wake.At)) {
			r.wakeLate = in.Wake.At.Sub(in.PlannedWake)
		}
	}
	phoneApps := mergedPhoneApps(in, phoneExtra)
	r.Activities = activityLines(in, events, phoneApps)
	r.TopDistractions = topDistractions(in, phoneApps)
	r.Hours = grid.hours(classes)
	r.YouTube = youtubeLines(in, loc)
	r.Games = categoryLines(in, phoneApps, "games", "games")
	r.Social = categoryLines(in, phoneApps, "social", "social")
	r.Sources = reportSources(in, loc, useSummary)
	r.PhoneApp = PhoneAppIssue(in.PhoneApp, in.To, in.PhoneAppSilent, loc)
	r.Blind = blindLines(in, r, cover, loc)
	r.Review = reviewDay(in, r, classes, loc)
	return r
}

func workEdges(classes []DayClass, from time.Time, loc *time.Location) (string, string) {
	first, last := productiveEdges(classes)
	if first < 0 {
		return "", ""
	}
	return minuteClock(from, first, loc), minuteClock(from, last+1, loc)
}

func productiveEdges(classes []DayClass) (int, int) {
	first, last := -1, -1
	for i, c := range classes {
		if c != ClassProductive {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	return first, last
}

func minuteClock(from time.Time, minute int, loc *time.Location) string {
	return from.Add(time.Duration(minute) * time.Minute).In(loc).Format("15:04")
}

func laptopCoverage(spans []LaptopSpan) []LaptopSpan {
	sorted := make([]LaptopSpan, 0, len(spans))
	for _, s := range spans {
		if s.End.After(s.Start) {
			sorted = append(sorted, LaptopSpan{Start: s.Start, End: s.End})
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start.Before(sorted[j].Start) })
	var out []LaptopSpan
	for _, s := range sorted {
		if n := len(out); n > 0 && s.Start.Sub(out[n-1].End) <= laptopCoverageGap {
			if s.End.After(out[n-1].End) {
				out[n-1].End = s.End
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

func outsideSpans(start, end time.Time, covered []LaptopSpan) []LaptopSpan {
	parts := []LaptopSpan{{Start: start, End: end}}
	for _, c := range covered {
		var next []LaptopSpan
		for _, p := range parts {
			if !c.Start.Before(p.End) || !c.End.After(p.Start) {
				next = append(next, p)
				continue
			}
			if c.Start.After(p.Start) {
				next = append(next, LaptopSpan{Start: p.Start, End: c.Start})
			}
			if c.End.Before(p.End) {
				next = append(next, LaptopSpan{Start: c.End, End: p.End})
			}
		}
		parts = next
	}
	return parts
}

func placeLaptopTimeline(g *minuteGrid, rep LaptopReport) bool {
	categories := map[string]string{}
	for _, a := range rep.Activities {
		if a.Category != "" {
			categories[normalizeName(a.Activity)] = a.Category
		}
	}
	placed := false
	for _, s := range rep.Timeline {
		category := s.Category
		if category == "" {
			category = categories[normalizeName(s.Activity)]
		}
		class := LaptopSpanClass(s.Kind, category)
		if class == ClassUnknown || !s.End.After(s.Start) {
			continue
		}
		g.add(s.Start, s.End, class, laptopSpanLabel(s))
		placed = true
	}
	return placed
}

func phoneSummaryUsable(in DayReportInput) bool {
	if in.PhoneSummary == nil {
		return false
	}
	if in.Phone == nil || in.Phone.Events == 0 {
		return true
	}
	placed := 0
	for _, a := range in.Phone.AppTotals {
		placed += a.Seconds
	}
	return max(placed, in.Phone.ForegroundSeconds)*2 < in.PhoneSummary.TotalSeconds()
}

func phoneSummaryExtra(in DayReportInput, use bool) []PhoneAppTotal {
	if !use {
		return nil
	}
	placed := map[string]int{}
	if in.Phone != nil {
		for _, a := range in.Phone.AppTotals {
			placed[a.Package] += a.Seconds
		}
	}
	var out []PhoneAppTotal
	for _, a := range in.PhoneSummary.Apps {
		extra := a.Seconds - placed[a.Package]
		if extra <= 0 {
			continue
		}
		label := a.Label
		if label == "" {
			label = a.Package
		}
		out = append(out, PhoneAppTotal{Package: a.Package, Label: label, Category: NormalizeCategory(a.Package, a.Category), Seconds: extra})
	}
	return out
}

func splitPhoneSeconds(apps []PhoneAppTotal) (int, int) {
	distraction, neutral := 0, 0
	for _, a := range apps {
		if Distracting(a.Category) {
			distraction += a.Seconds
		} else {
			neutral += a.Seconds
		}
	}
	return distraction, neutral
}

func mergedPhoneApps(in DayReportInput, extra []PhoneAppTotal) []PhoneAppTotal {
	var out []PhoneAppTotal
	index := map[string]int{}
	add := func(a PhoneAppTotal) {
		if i, ok := index[a.Package]; ok {
			out[i].Seconds += a.Seconds
			return
		}
		index[a.Package] = len(out)
		out = append(out, a)
	}
	if in.Phone != nil {
		for _, a := range in.Phone.AppTotals {
			add(a)
		}
	}
	for _, a := range extra {
		add(a)
	}
	return out
}

func phoneAppClass(category string) DayClass {
	switch {
	case Distracting(category):
		return ClassDistraction
	case category == categoryStudy:
		return ClassProductive
	}
	return ClassNeutral
}

func moveMinutes(counts map[DayClass]int, to DayClass, minutes int, from ...DayClass) int {
	moved := 0
	for _, src := range from {
		if minutes <= moved {
			break
		}
		take := min(minutes-moved, counts[src])
		counts[src] -= take
		counts[to] += take
		moved += take
	}
	return moved
}

func laptopClassMinutes(r LaptopReport) (int, int) {
	distraction, neutral := 0, 0
	for _, a := range r.Activities {
		switch LaptopActivityClass(a.Kind, a.Category) {
		case ClassDistraction:
			distraction += a.Seconds
		case ClassNeutral:
			neutral += a.Seconds
		}
	}
	return distraction / 60, neutral / 60
}

func percentOf(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return int(math.Round(float64(part) * 100 / float64(whole)))
}

func roundMinutes(seconds int) int {
	return (seconds + 30) / 60
}

func parseClock(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	return hh*60 + mm, true
}

func plannedEvents(tasks []models.DayTask, date string, loc *time.Location, until time.Time) []plannedEvent {
	var out []plannedEvent
	for _, t := range tasks {
		if t.Kind != models.DayTaskEvent || skippedStatuses[t.Status] {
			continue
		}
		sm, okStart := parseClock(t.Start)
		em, okEnd := parseClock(t.End)
		if !okStart || !okEnd {
			continue
		}
		if em <= sm {
			em += 1440
		}
		start, err := MinuteOfLocalDay(loc, date, sm)
		if err != nil || !start.Before(until) {
			continue
		}
		end, err := MinuteOfLocalDay(loc, date, em)
		if err != nil {
			continue
		}
		if end.After(until) {
			end = until
		}
		out = append(out, plannedEvent{Title: t.Title, Start: start, End: end, Sport: IsSportTitle(t.Title), Source: EventByPlan})
	}
	return out
}

// workoutSecondsBefore is the band workout time before the report window, each second once: the
// same workout often arrives twice (the band app and the phone both write it).
func workoutSecondsBefore(workouts []HealthSession, from time.Time) int {
	spans := make([]LaptopSpan, 0, len(workouts))
	for _, w := range workouts {
		end := w.End
		if end.After(from) {
			end = from
		}
		if end.After(w.Start) {
			spans = append(spans, LaptopSpan{Start: w.Start, End: end})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start.Before(spans[j].Start) })
	total := time.Duration(0)
	var cur LaptopSpan
	for i, s := range spans {
		switch {
		case i == 0:
			cur = s
		case !s.Start.After(cur.End):
			if s.End.After(cur.End) {
				cur.End = s.End
			}
		default:
			total += cur.End.Sub(cur.Start)
			cur = s
		}
	}
	if len(spans) > 0 {
		total += cur.End.Sub(cur.Start)
	}
	return int(total / time.Second)
}

type minuteGrid struct {
	from    time.Time
	loc     *time.Location
	size    int
	seconds []map[DayClass]time.Duration
	labels  map[string]map[DayClass]map[string]time.Duration
}

func newMinuteGrid(from time.Time, size int, loc *time.Location) *minuteGrid {
	g := &minuteGrid{from: from, loc: loc, size: size, labels: map[string]map[DayClass]map[string]time.Duration{}}
	g.seconds = make([]map[DayClass]time.Duration, size)
	for i := range g.seconds {
		g.seconds[i] = map[DayClass]time.Duration{}
	}
	return g
}

func (g *minuteGrid) hourKey(i int) string {
	return g.from.Add(time.Duration(i) * time.Minute).In(g.loc).Format("2006-01-02 15")
}

func (g *minuteGrid) add(start, end time.Time, class DayClass, label string) int {
	windowEnd := g.from.Add(time.Duration(g.size) * time.Minute)
	if start.Before(g.from) {
		start = g.from
	}
	if end.After(windowEnd) {
		end = windowEnd
	}
	total := time.Duration(0)
	for cur := start; cur.Before(end); {
		bucket := int(cur.Sub(g.from) / time.Minute)
		if bucket >= g.size {
			break
		}
		bucketEnd := g.from.Add(time.Duration(bucket+1) * time.Minute)
		segEnd := end
		if bucketEnd.Before(segEnd) {
			segEnd = bucketEnd
		}
		d := segEnd.Sub(cur)
		g.seconds[bucket][class] += d
		key := g.hourKey(bucket)
		if g.labels[key] == nil {
			g.labels[key] = map[DayClass]map[string]time.Duration{}
		}
		if g.labels[key][class] == nil {
			g.labels[key][class] = map[string]time.Duration{}
		}
		g.labels[key][class][label] += d
		total += d
		cur = segEnd
	}
	return int(total / time.Second)
}

func (g *minuteGrid) resolve() []DayClass {
	out := make([]DayClass, g.size)
	for i, secs := range g.seconds {
		best := ClassUnknown
		var total, maxD time.Duration
		maxClass := ClassUnknown
		for _, c := range dayClasses {
			d := secs[c]
			if d <= 0 {
				continue
			}
			total += d
			if d >= minuteClassThreshold && classPriority[c] > classPriority[best] {
				best = c
			}
			if d > maxD {
				maxD, maxClass = d, c
			}
		}
		if best == ClassUnknown && total >= minuteClassThreshold {
			best = maxClass
		}
		out[i] = best
	}
	return out
}

func (g *minuteGrid) hours(classes []DayClass) []HourLine {
	var out []HourLine
	var keys []string
	counts := map[string]map[DayClass]int{}
	first := map[string]int{}
	last := map[string]int{}
	for i, c := range classes {
		key := g.hourKey(i)
		if _, ok := counts[key]; !ok {
			counts[key] = map[DayClass]int{}
			first[key] = i
			keys = append(keys, key)
		}
		counts[key][c]++
		last[key] = i
	}
	for _, key := range keys {
		line := HourLine{
			From: g.from.Add(time.Duration(first[key]) * time.Minute).In(g.loc).Format("15:04"),
			To:   g.from.Add(time.Duration(last[key]+1) * time.Minute).In(g.loc).Format("15:04"),
		}
		for _, c := range dayClasses {
			m := counts[key][c]
			if m == 0 {
				continue
			}
			part := HourPart{Class: c, Minutes: m}
			if c != ClassUnknown && c != ClassAway {
				part.Top = topLabel(g.labels[key][c])
			}
			line.Parts = append(line.Parts, part)
		}
		sort.SliceStable(line.Parts, func(i, j int) bool { return line.Parts[i].Minutes > line.Parts[j].Minutes })
		out = append(out, line)
	}
	return out
}

func topLabel(labels map[string]time.Duration) string {
	best, bestD := "", time.Duration(0)
	for label, d := range labels {
		if d > bestD || (d == bestD && label < best) {
			best, bestD = label, d
		}
	}
	return best
}

func longestFocus(classes []DayClass, from time.Time, loc *time.Location) FocusStretch {
	bestStart, bestEnd := -1, -1
	runStart, lastProductive := -1, -1
	for i, c := range classes {
		switch c {
		case ClassProductive:
			if runStart < 0 || i-lastProductive-1 > focusBridgeMinutes {
				runStart = i
			}
			lastProductive = i
			if bestStart < 0 || lastProductive-runStart > bestEnd-bestStart {
				bestStart, bestEnd = runStart, lastProductive
			}
		case ClassDistraction:
			runStart, lastProductive = -1, -1
		}
	}
	if bestStart < 0 {
		return FocusStretch{}
	}
	return FocusStretch{
		Minutes: bestEnd - bestStart + 1,
		From:    from.Add(time.Duration(bestStart) * time.Minute).In(loc).Format("15:04"),
		To:      from.Add(time.Duration(bestEnd+1) * time.Minute).In(loc).Format("15:04"),
	}
}

func planStats(efforts []EffortLine, pomo *models.PomodoroSummary) PlanStats {
	stats := PlanStats{EffortTotal: len(efforts)}
	var fractions []float64
	if pomo != nil {
		stats.PomodoroCredit = pomo.Credit
	}
	if pomo != nil && pomo.Total > 0 {
		stats.PomodoroTotal = pomo.Total
		fractions = append(fractions, math.Min(pomo.Credit/float64(pomo.Total), 1))
	}
	effortSum, largestLeft := 0.0, 0
	for _, e := range efforts {
		effortSum += e.share()
		if e.Closed {
			stats.EffortDone++
			continue
		}
		if left := e.Goal - e.Done; left > largestLeft {
			largestLeft = left
			stats.LargestLeftover = e.Title
		}
	}
	if len(efforts) > 0 {
		fractions = append(fractions, effortSum/float64(len(efforts)))
	}
	if len(fractions) > 0 {
		sum := 0.0
		for _, f := range fractions {
			sum += f
		}
		pct := int(math.Round(sum / float64(len(fractions)) * 100))
		stats.Percent = &pct
	}
	return stats
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func scoreDay(r DayReport) ([]ScorePart, float64) {
	p := float64(r.ProductiveMinutes)
	d := float64(r.DistractionMinutes)
	volume := weightVolume * math.Min(p/float64(r.TargetMinutes), 1)
	focus := weightFocus * math.Min(float64(r.LongestFocus.Minutes)/fullFocusMinutes, 1)
	coverage := 0.0
	if r.WindowMinutes > 0 {
		coverage = float64(r.WindowMinutes-r.UnknownMinutes) / float64(r.WindowMinutes)
	}
	balance := 0.0
	balanceDetail := "отвлечения на телефоне не измерены"
	if r.PhoneMeasured {
		if p+d > 0 {
			balance = weightBalance * p / (p + d) * coverage
		}
		balanceDetail = "полезное время " + DurationText(r.ProductiveMinutes) + " против отвлечений " + DurationText(r.DistractionMinutes) + ", данных " + strconv.Itoa(r.CoveragePercent) + "%"
	}
	sport := weightSport * math.Min(float64(r.SportMinutes)/fullSportMinutes, 1)
	plan := 0.0
	planDetail := "план неизвестен"
	if r.Plan.Percent != nil {
		plan = weightPlan * float64(*r.Plan.Percent) / 100
		planDetail = "план выполнен на " + strconv.Itoa(*r.Plan.Percent) + "%"
	}
	pickups := 0.0
	pickupDetail := "данных телефона нет"
	if r.Pickups != nil {
		if excess := float64(*r.Pickups - freePickups); excess > 0 {
			pickups = -pickupPenalty * math.Min(excess/pickupsToFullPenalty, 1)
		}
		pickupDetail = "разблокировок " + strconv.Itoa(*r.Pickups)
	}
	parts := []ScorePart{
		{Key: "volume", Title: "объём", Points: round2(volume), Max: weightVolume, Detail: "полезное время " + DurationText(r.ProductiveMinutes) + " из цели " + DurationText(r.TargetMinutes)},
		{Key: "focus", Title: "фокус", Points: round2(focus), Max: weightFocus, Detail: "самый длинный фокус " + DurationText(r.LongestFocus.Minutes)},
		{Key: "balance", Title: "баланс", Points: round2(balance), Max: weightBalance, Detail: balanceDetail},
		{Key: "sport", Title: "спорт", Points: round2(sport), Max: weightSport, Detail: "спорт " + DurationText(r.SportMinutes)},
		{Key: "plan", Title: "план", Points: round2(plan), Max: weightPlan, Detail: planDetail},
		{Key: "pickups", Title: "разблокировки", Points: round2(pickups), Max: 0, Detail: pickupDetail},
	}
	total := volume + focus + balance + sport + plan + pickups
	total = math.Max(0, math.Min(10, total))
	return parts, math.Round(total*10) / 10
}

func activityLines(in DayReportInput, events []plannedEvent, phoneApps []PhoneAppTotal) []ActivityLine {
	lines := []ActivityLine{}
	laptopProductive := false
	if in.Laptop != nil && in.Laptop.Recorded() {
		for _, a := range in.Laptop.Activities {
			class := LaptopActivityClass(a.Kind, a.Category)
			minutes := roundMinutes(a.Seconds)
			if class == ClassUnknown || minutes == 0 {
				continue
			}
			lines = append(lines, ActivityLine{Name: LaptopActivityName(a.Activity, a.Category), Source: sourceLaptop, Class: class, Minutes: minutes})
			if class == ClassProductive {
				laptopProductive = true
			}
		}
	}
	if !laptopProductive {
		byTitle := map[string]time.Duration{}
		var order []string
		for _, s := range in.Sessions {
			start, end := clampSpan(s.Start, s.End, in.From, in.To)
			if !end.After(start) {
				continue
			}
			if _, ok := byTitle[s.Title]; !ok {
				order = append(order, s.Title)
			}
			byTitle[s.Title] += end.Sub(start)
		}
		for _, title := range order {
			if m := roundMinutes(int(byTitle[title] / time.Second)); m > 0 {
				lines = append(lines, ActivityLine{Name: title, Source: sourcePomodoro, Class: ClassProductive, Minutes: m})
			}
		}
	}
	for _, a := range phoneApps {
		if m := roundMinutes(a.Seconds); m > 0 {
			lines = append(lines, ActivityLine{Name: a.Label, Source: sourcePhone, Class: phoneAppClass(a.Category), Minutes: m})
		}
	}
	for _, ev := range events {
		start, end := clampSpan(ev.Start, ev.End, in.From, in.To)
		if !end.After(start) {
			continue
		}
		lines = append(lines, ActivityLine{Name: ev.Title, Source: sourceFact, Class: ev.class(), Minutes: int(end.Sub(start) / time.Minute)})
	}
	lines = mergeActivities(lines)
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Minutes != lines[j].Minutes {
			return lines[i].Minutes > lines[j].Minutes
		}
		return lines[i].Name < lines[j].Name
	})
	return lines
}

func mergeActivities(lines []ActivityLine) []ActivityLine {
	out := []ActivityLine{}
	index := map[string]int{}
	for _, l := range lines {
		key := normalizeName(l.Name) + "|" + string(l.Class)
		i, ok := index[key]
		if !ok {
			index[key] = len(out)
			out = append(out, l)
			continue
		}
		out[i].Minutes += l.Minutes
		if !containsSource(out[i].Source, l.Source) {
			out[i].Source += ", " + l.Source
		}
	}
	return out
}

func containsSource(list, source string) bool {
	for _, s := range strings.Split(list, ", ") {
		if s == source {
			return true
		}
	}
	return false
}

func clampSpan(start, end, from, to time.Time) (time.Time, time.Time) {
	if start.Before(from) {
		start = from
	}
	if end.After(to) {
		end = to
	}
	return start, end
}

func topDistractions(in DayReportInput, phoneApps []PhoneAppTotal) []NamedMinutes {
	out := []NamedMinutes{}
	for _, a := range phoneApps {
		if Distracting(a.Category) {
			if m := roundMinutes(a.Seconds); m > 0 {
				out = append(out, NamedMinutes{Name: a.Label, Source: sourcePhone, Minutes: m})
			}
		}
	}
	if in.Laptop != nil {
		for _, a := range in.Laptop.Activities {
			if LaptopActivityClass(a.Kind, a.Category) == ClassDistraction {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: LaptopActivityName(a.Activity, a.Category), Source: sourceLaptop, Minutes: m})
				}
			}
		}
	}
	sortNamed(out)
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func sortNamed(items []NamedMinutes) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Minutes != items[j].Minutes {
			return items[i].Minutes > items[j].Minutes
		}
		return items[i].Name < items[j].Name
	})
}

func isVideoApp(pkg, category string) bool {
	p := strings.ToLower(pkg)
	return category == "video" || (strings.Contains(p, "youtube") && !strings.Contains(p, "music"))
}

func youtubeLines(in DayReportInput, loc *time.Location) []TitleLine {
	out := []TitleLine{}
	index := map[string]int{}
	add := func(line TitleLine) {
		key := strings.ToLower(line.Title)
		if i, ok := index[key]; ok {
			out[i].Minutes += line.Minutes
			return
		}
		index[key] = len(out)
		out = append(out, line)
	}
	if in.Phone != nil {
		for _, m := range in.Phone.MediaTotals {
			if m.Title == "" || !isVideoApp(m.Package, m.Category) {
				continue
			}
			add(TitleLine{Title: m.Title, Channel: m.Artist, Minutes: roundMinutes(m.Seconds), Source: sourcePhone})
		}
	}
	if in.Laptop != nil && in.Laptop.Browser != nil {
		durations := map[string]int{}
		for _, v := range in.Laptop.Browser.Visits {
			if v.URL != "" {
				durations[v.URL] += v.DurationSeconds
			}
		}
		for _, y := range in.Laptop.Browser.YouTube {
			if y.Title == "" {
				continue
			}
			line := TitleLine{Title: y.Title, Minutes: roundMinutes(durations[y.URL]), Source: browserSource(y.Origin)}
			if y.Time != nil {
				if y.Time.Before(in.From) || !y.Time.Before(in.To) {
					continue
				}
				line.At = y.Time.In(loc).Format("15:04")
			}
			add(line)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Minutes > out[j].Minutes })
	return out
}

func browserSource(origin string) string {
	if origin == "synced" {
		return "браузер другого устройства"
	}
	return sourceLaptop
}

func categoryLines(in DayReportInput, phoneApps []PhoneAppTotal, phoneCategory, laptopCategory string) []NamedMinutes {
	out := []NamedMinutes{}
	for _, a := range phoneApps {
		if a.Category == phoneCategory {
			if m := roundMinutes(a.Seconds); m > 0 {
				out = append(out, NamedMinutes{Name: a.Label, Source: sourcePhone, Minutes: m})
			}
		}
	}
	if in.Laptop != nil {
		for _, a := range in.Laptop.Activities {
			if a.Category == laptopCategory {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: LaptopActivityName(a.Activity, a.Category), Source: sourceLaptop, Minutes: m})
				}
			}
		}
	}
	sortNamed(out)
	return out
}

func reportSources(in DayReportInput, loc *time.Location, phoneSummary bool) []SourceStatus {
	tasks := SourceStatus{Name: "задачи", OK: in.TasksOK}
	if !tasks.OK {
		tasks.Note = withReason("сервис задач недоступен", in.TasksErr)
	}
	pomodoro := SourceStatus{Name: "помидоры", OK: in.SessionsOK}
	if !pomodoro.OK {
		pomodoro.Note = withReason("приложение помидора не на связи", in.SessionsErr)
	}
	laptop := SourceStatus{Name: "ноутбук", OK: in.Laptop != nil && in.Laptop.Recorded()}
	browser := SourceStatus{Name: "браузер", OK: in.Laptop != nil && in.Laptop.BrowserState == BrowserOK}
	switch {
	case in.Laptop == nil:
		laptop.Note = withReason("отчёт активности ноутбука недоступен", in.LaptopErr)
		browser.Note = "нет отчёта ноутбука"
	case !laptop.OK:
		laptop.Note = "трекер активности ноутбука ничего не записал"
	}
	if in.Laptop != nil {
		switch in.Laptop.BrowserState {
		case BrowserAbsent:
			browser.Note = "в отчёте ноутбука нет истории браузера"
		case BrowserUnreadable:
			browser.Note = "история браузера пришла в непонятном формате"
		}
	}
	phone := SourceStatus{Name: "телефон", OK: (in.Phone != nil && in.Phone.Events > 0) || phoneSummary}
	switch {
	case !phone.OK:
		phone.Note = withCause("события телефона за этот день не приходили"+lastSeenText(in.PhoneLastSeen, loc), phoneAppCause(in.PhoneApp, aboutScreen))
	case phoneSummary:
		phone.Note = "сводка приложения на " + in.PhoneSummary.At.In(loc).Format("15:04") + ", без раскладки по часам"
	case in.Phone.LastEventAt != nil:
		phone.Note = "до " + in.Phone.LastEventAt.In(loc).Format("15:04")
	}
	band := SourceStatus{Name: "браслет", OK: in.HealthOK && len(in.Health) > 0}
	switch {
	case !in.HealthOK:
		band.Note = "сон и тренировки не прочитаны"
	case !band.OK:
		band.Note = withCause("сон и тренировки из Health Connect за сутки не приходили"+lastSeenText(in.BandLastSeen, loc), phoneAppCause(in.PhoneApp, aboutHealth))
	}
	out := []SourceStatus{tasks, pomodoro, laptop, browser, phone, band}
	if band.OK && NightSleep(in.Health, in.Date, loc) == nil {
		out = append(out, SourceStatus{Name: "сон", Note: withCause("сон за эту ночь из Health Connect не приходил", phoneAppCause(in.PhoneApp, aboutSleep))})
	}
	return out
}

func withCause(note, cause string) string {
	if cause == "" {
		return note
	}
	return note + ", " + cause
}

func withReason(note, reason string) string {
	if reason == "" {
		return note
	}
	return note + " (" + reason + ")"
}

// lastSeenText says when a phone source last delivered anything, so a broken sync reads as one.
func lastSeenText(at *time.Time, loc *time.Location) string {
	if at == nil || at.IsZero() {
		return " (от телефона не приходило ничего)"
	}
	return " (последние данные пришли " + at.In(loc).Format("02.01 15:04") + ")"
}
