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
	ClassUnknown     DayClass = "unknown"
)

const (
	DefaultTargetProductiveMinutes = 360
	DefaultDayReportMinute         = 1320

	minuteClassThreshold = 30 * time.Second
	focusBridgeMinutes   = 2
	fullFocusMinutes     = 90
	fullSportMinutes     = 60
	freePickups          = 50
	pickupsToFullPenalty = 100

	weightVolume  = 4.5
	weightFocus   = 1.5
	weightBalance = 2.0
	weightSport   = 1.0
	weightPlan    = 1.0
	pickupPenalty = 0.5

	sourcePhone    = "телефон"
	sourceLaptop   = "ноутбук"
	sourcePomodoro = "помидоры"
	sourceSchedule = "по расписанию"
)

var dayClasses = []DayClass{ClassProductive, ClassSport, ClassDistraction, ClassNeutral, ClassUnknown}

var classTitles = map[DayClass]string{
	ClassProductive:  "продуктивно",
	ClassSport:       "спорт",
	ClassDistraction: "отвлечения",
	ClassNeutral:     "нейтрально",
	ClassUnknown:     "без данных",
}

var classPriority = map[DayClass]int{
	ClassUnknown:     0,
	ClassNeutral:     1,
	ClassSport:       2,
	ClassProductive:  3,
	ClassDistraction: 4,
}

var sportWords = []string{
	"зал", "трениров", "спорт", "фитнес", "пробежк", "бег ", "йог", "плаван", "бассейн", "зарядк",
	"турник", "растяжк", "кардио", "велотрен", "gym", "workout", "fitness", "running", "yoga", "swim",
}

var logisticsWords = []string{"сбор", "дорог", "путь", "поездк", "доехать", "обратно", "commute", "travel"}

var skippedStatuses = map[string]bool{"skipped": true, "missed": true, "rescheduled": true}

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
	UnknownMinutes      int            `json:"unknown_minutes"`
	UnplacedProductive  int            `json:"unplaced_productive_minutes"`
	UnplacedDistraction int            `json:"unplaced_distraction_minutes"`
	FocusMinutes        int            `json:"focus_minutes"`
	LaptopUsefulMinutes int            `json:"laptop_useful_minutes"`
	LongestFocus        FocusStretch   `json:"longest_focus"`
	Pickups             *int           `json:"pickups"`
	PhoneScreenMinutes  *int           `json:"phone_screen_minutes"`
	PhoneDataUntil      string         `json:"phone_data_until,omitempty"`
	Plan                PlanStats      `json:"plan"`
	Score               float64        `json:"score"`
	ScoreParts          []ScorePart    `json:"score_parts"`
	Activities          []ActivityLine `json:"activities"`
	TopDistractions     []NamedMinutes `json:"top_distractions"`
	Hours               []HourLine     `json:"hours"`
	YouTube             []TitleLine    `json:"youtube"`
	Games               []NamedMinutes `json:"games"`
	Social              []NamedMinutes `json:"social"`
	Sources             []SourceStatus `json:"sources"`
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
	Title string
	Start time.Time
	End   time.Time
	Sport bool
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
	}

	grid := newMinuteGrid(in.From, window, loc)
	focusSeconds := 0
	for _, s := range in.Sessions {
		focusSeconds += grid.add(s.Start, s.End, ClassProductive, s.Title)
	}
	r.FocusMinutes = focusSeconds / 60
	if in.Phone != nil {
		for _, iv := range in.Phone.Apps {
			grid.add(iv.Start, iv.End, phoneAppClass(iv.Category), iv.Label)
		}
	}
	events := plannedEvents(in.Tasks, in.Date, loc, in.To)
	for _, ev := range events {
		class := ClassNeutral
		if ev.Sport {
			class = ClassSport
		}
		grid.add(ev.Start, ev.End, class, ev.Title)
	}

	classes := grid.resolve()
	counts := map[DayClass]int{}
	for _, c := range classes {
		counts[c]++
	}
	if in.Laptop != nil && in.Laptop.Recorded() {
		r.LaptopUsefulMinutes = in.Laptop.UsefulSeconds() / 60
		r.UnplacedProductive = moveUnknown(counts, ClassProductive, r.LaptopUsefulMinutes-counts[ClassProductive])
		distraction, neutral := laptopClassMinutes(*in.Laptop)
		r.UnplacedDistraction = moveUnknown(counts, ClassDistraction, distraction)
		moveUnknown(counts, ClassNeutral, neutral)
	}
	r.ProductiveMinutes = counts[ClassProductive]
	r.SportMinutes = counts[ClassSport]
	r.DistractionMinutes = counts[ClassDistraction]
	r.NeutralMinutes = counts[ClassNeutral]
	r.UnknownMinutes = counts[ClassUnknown]
	for _, c := range dayClasses {
		r.Classes = append(r.Classes, ClassTotal{Class: c, Title: classTitles[c], Minutes: counts[c], Percent: percentOf(counts[c], window)})
	}

	r.LongestFocus = longestFocus(classes, in.From, loc)
	if in.Phone != nil && in.Phone.Events > 0 {
		pickups := in.Phone.Pickups()
		screen := in.Phone.ScreenOnSeconds / 60
		r.Pickups = &pickups
		r.PhoneScreenMinutes = &screen
		if in.Phone.LastEventAt != nil {
			r.PhoneDataUntil = in.Phone.LastEventAt.In(loc).Format("15:04")
		}
	}
	r.Plan = planStats(in.Tasks, in.Pomodoro)
	r.ScoreParts, r.Score = scoreDay(r)
	r.Activities = activityLines(in, events)
	r.TopDistractions = topDistractions(in)
	r.Hours = grid.hours(classes)
	r.YouTube = youtubeLines(in, loc)
	r.Games = categoryLines(in, "games", "games")
	r.Social = categoryLines(in, "social", "social")
	r.Sources = reportSources(in, loc)
	return r
}

func phoneAppClass(category string) DayClass {
	if Distracting(category) {
		return ClassDistraction
	}
	return ClassNeutral
}

func moveUnknown(counts map[DayClass]int, to DayClass, minutes int) int {
	if minutes <= 0 {
		return 0
	}
	if minutes > counts[ClassUnknown] {
		minutes = counts[ClassUnknown]
	}
	counts[ClassUnknown] -= minutes
	counts[to] += minutes
	return minutes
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
		out = append(out, plannedEvent{Title: t.Title, Start: start, End: end, Sport: IsSportTitle(t.Title)})
	}
	return out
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
			if c != ClassUnknown {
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

func planStats(tasks []models.DayTask, pomo *models.PomodoroSummary) PlanStats {
	var stats PlanStats
	var fractions []float64
	if pomo != nil && pomo.Total > 0 {
		stats.PomodoroCredit = pomo.Credit
		stats.PomodoroTotal = pomo.Total
		fractions = append(fractions, math.Min(pomo.Credit/float64(pomo.Total), 1))
	}
	var effortSum float64
	largestLeft := 0
	for _, t := range tasks {
		if t.Kind != models.DayTaskEffort {
			continue
		}
		stats.EffortTotal++
		frac := 0.0
		switch {
		case t.Status == "completed":
			frac = 1
		case skippedStatuses[t.Status]:
			frac = 0
		case t.EffortMinutes > 0:
			frac = math.Min(float64(t.ProgressMinutes)/float64(t.EffortMinutes), 1)
		}
		if frac >= 1 {
			stats.EffortDone++
		}
		if left := t.EffortMinutes - t.ProgressMinutes; t.Status != "completed" && !skippedStatuses[t.Status] && left > largestLeft {
			largestLeft = left
			stats.LargestLeftover = t.Title
		}
		effortSum += frac
	}
	if stats.EffortTotal > 0 {
		fractions = append(fractions, effortSum/float64(stats.EffortTotal))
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
	balance := 0.0
	if p+d > 0 {
		balance = weightBalance * p / (p + d)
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
		{Key: "volume", Title: "объём", Points: round2(volume), Max: weightVolume, Detail: "продуктивно " + DurationText(r.ProductiveMinutes) + " из цели " + DurationText(r.TargetMinutes)},
		{Key: "focus", Title: "фокус", Points: round2(focus), Max: weightFocus, Detail: "самый длинный фокус " + DurationText(r.LongestFocus.Minutes)},
		{Key: "balance", Title: "баланс", Points: round2(balance), Max: weightBalance, Detail: "продуктивно " + DurationText(r.ProductiveMinutes) + " против отвлечений " + DurationText(r.DistractionMinutes)},
		{Key: "sport", Title: "спорт", Points: round2(sport), Max: weightSport, Detail: "спорт " + DurationText(r.SportMinutes)},
		{Key: "plan", Title: "план", Points: round2(plan), Max: weightPlan, Detail: planDetail},
		{Key: "pickups", Title: "разблокировки", Points: round2(pickups), Max: 0, Detail: pickupDetail},
	}
	total := volume + focus + balance + sport + plan + pickups
	total = math.Max(0, math.Min(10, total))
	return parts, math.Round(total*10) / 10
}

func activityLines(in DayReportInput, events []plannedEvent) []ActivityLine {
	lines := []ActivityLine{}
	laptopProductive := false
	if in.Laptop != nil && in.Laptop.Recorded() {
		for _, a := range in.Laptop.Activities {
			class := LaptopActivityClass(a.Kind, a.Category)
			minutes := roundMinutes(a.Seconds)
			if class == ClassUnknown || minutes == 0 {
				continue
			}
			name := strings.TrimSpace(a.Activity)
			if name == "" {
				name = a.Category
			}
			lines = append(lines, ActivityLine{Name: name, Source: sourceLaptop, Class: class, Minutes: minutes})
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
	if in.Phone != nil {
		for _, a := range in.Phone.AppTotals {
			if m := roundMinutes(a.Seconds); m > 0 {
				lines = append(lines, ActivityLine{Name: a.Label, Source: sourcePhone, Class: phoneAppClass(a.Category), Minutes: m})
			}
		}
	}
	for _, ev := range events {
		start, end := clampSpan(ev.Start, ev.End, in.From, in.To)
		if !end.After(start) {
			continue
		}
		class := ClassNeutral
		if ev.Sport {
			class = ClassSport
		}
		lines = append(lines, ActivityLine{Name: ev.Title, Source: sourceSchedule, Class: class, Minutes: int(end.Sub(start) / time.Minute)})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Minutes != lines[j].Minutes {
			return lines[i].Minutes > lines[j].Minutes
		}
		return lines[i].Name < lines[j].Name
	})
	return lines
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

func topDistractions(in DayReportInput) []NamedMinutes {
	out := []NamedMinutes{}
	if in.Phone != nil {
		for _, a := range in.Phone.AppTotals {
			if Distracting(a.Category) {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: a.Label, Source: sourcePhone, Minutes: m})
				}
			}
		}
	}
	if in.Laptop != nil {
		for _, a := range in.Laptop.Activities {
			if LaptopActivityClass(a.Kind, a.Category) == ClassDistraction {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: a.Activity, Source: sourceLaptop, Minutes: m})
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

func categoryLines(in DayReportInput, phoneCategory, laptopCategory string) []NamedMinutes {
	out := []NamedMinutes{}
	if in.Phone != nil {
		for _, a := range in.Phone.AppTotals {
			if a.Category == phoneCategory {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: a.Label, Source: sourcePhone, Minutes: m})
				}
			}
		}
	}
	if in.Laptop != nil {
		for _, a := range in.Laptop.Activities {
			if a.Category == laptopCategory {
				if m := roundMinutes(a.Seconds); m > 0 {
					out = append(out, NamedMinutes{Name: a.Activity, Source: sourceLaptop, Minutes: m})
				}
			}
		}
	}
	sortNamed(out)
	return out
}

func reportSources(in DayReportInput, loc *time.Location) []SourceStatus {
	tasks := SourceStatus{Name: "задачи", OK: in.TasksOK}
	if !tasks.OK {
		tasks.Note = "сервис задач недоступен"
	}
	pomodoro := SourceStatus{Name: "помидоры", OK: in.SessionsOK}
	if !pomodoro.OK {
		pomodoro.Note = "приложение помидора не на связи"
	}
	laptop := SourceStatus{Name: "ноутбук", OK: in.Laptop != nil && in.Laptop.Recorded()}
	browser := SourceStatus{Name: "браузер", OK: in.Laptop != nil && in.Laptop.BrowserState == BrowserOK}
	switch {
	case in.Laptop == nil:
		laptop.Note = "отчёт активности ноутбука недоступен"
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
	phone := SourceStatus{Name: "телефон", OK: in.Phone != nil && in.Phone.Events > 0}
	if phone.OK && in.Phone.LastEventAt != nil {
		phone.Note = "до " + in.Phone.LastEventAt.In(loc).Format("15:04")
	}
	if !phone.OK {
		phone.Note = "события телефона за этот день не приходили"
	}
	return []SourceStatus{tasks, pomodoro, laptop, browser, phone}
}
