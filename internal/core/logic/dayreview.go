package logic

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	lateWakeAfter       = 45 * time.Minute
	lateBedtimeAfter    = 90 * time.Minute
	neededSleep         = 8 * time.Hour
	shortSleepMinutes   = 390
	goodSleepMinutes    = 420
	heavyDistraction    = 45
	lightDistraction    = 30
	distractionBridge   = 10
	longBreakMinutes    = 75
	slowStartMinutes    = 150
	earlyStopMinutes    = 120
	solidFocusMinutes   = 60
	manyPickups         = 100
	enoughHistory       = 3
	noticeableChange    = 45
	recentDays          = 6
	untouchedGoalCap    = 120
	untouchedStreakCap  = 10
	untouchedDayWeight  = 5
	stuckDays           = 5
	mealsForConclusion  = 2
	reviewGoodLimit     = 2
	reviewBadLimit      = 3
	reviewNamesPerPoint = 3

	tellRise        = "rise"
	tellSleep       = "sleep"
	tellDistraction = "distraction"
	tellBreak       = "break"
	tellStop        = "stop"
	tellStart       = "start"
	tellIdle        = "idle"
	tellTasks       = "tasks"
	tellWorkout     = "workout"
	tellPickups     = "pickups"
	tellVolume      = "volume"
	tellFocus       = "focus"
)

type DayReview struct {
	Headline string   `json:"headline"`
	Good     []string `json:"good"`
	Bad      []string `json:"bad"`
	Tomorrow string   `json:"tomorrow,omitempty"`

	told map[string]bool
}

type finding struct {
	key    string
	good   bool
	weight int
	text   string
	step   string
}

type reviewFacts struct {
	in      DayReportInput
	r       DayReport
	classes []DayClass
	loc     *time.Location
}

func reviewDay(in DayReportInput, r DayReport, classes []DayClass, loc *time.Location) DayReview {
	f := reviewFacts{in: in, r: r, classes: classes, loc: loc}
	var found []finding
	for _, look := range []func() (finding, bool){
		f.lateRise, f.shortSleep, f.distractions, f.longBreak, f.earlyStop, f.slowStart, f.idleDay, f.untouchedTasks,
		f.missedWorkout, f.pickups, f.volume, f.allTasks, f.longFocus, f.workout, f.goodSleep, f.littleDistraction,
	} {
		if item, ok := look(); ok {
			found = append(found, item)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].weight > found[j].weight })
	review := DayReview{Good: []string{}, Bad: []string{}, told: map[string]bool{}}
	for i, item := range found {
		if !item.good && review.Tomorrow == "" {
			review.Tomorrow = item.step
		}
		switch {
		case i == 0:
			review.Headline = item.text
		case item.good && len(review.Good) < reviewGoodLimit:
			review.Good = append(review.Good, item.text)
		case !item.good && len(review.Bad) < reviewBadLimit:
			review.Bad = append(review.Bad, item.text)
		default:
			continue
		}
		review.told[item.key] = true
	}
	return review
}

func (f reviewFacts) bedtimeStep() string {
	if f.in.PlannedWake.IsZero() {
		return ""
	}
	wake := f.in.PlannedWake.In(f.loc)
	if night := NightSleep(f.in.Health, f.in.Date, f.loc); night != nil && night.Start.Sub(wake.Add(-neededSleep)) >= lateBedtimeAfter {
		earlier := night.Start.In(f.loc).Add(-time.Hour).Truncate(10 * time.Minute)
		return "лечь до " + earlier.Format("15:04") + ", на час раньше, чем в ночь на " + reportDateText(f.in.Date) + "; для подъёма в " + wake.Format("15:04") + " отбой нужен в " + wake.Add(-neededSleep).Format("15:04")
	}
	return "лечь до " + wake.Add(-neededSleep).Format("15:04") + ", тогда к подъёму в " + wake.Format("15:04") + " выйдет 8 часов сна"
}

func (f reviewFacts) lateRise() (finding, bool) {
	if f.r.wakeLate < lateWakeAfter {
		return finding{}, false
	}
	late := int(f.r.wakeLate / time.Minute)
	text := "Подъём в " + f.r.Wake + ", на " + DurationText(late) + " позже плана"
	if f.r.WakeSource == WakeByActivity {
		text = "Первая активность в " + f.r.Wake + ", на " + DurationText(late) + " позже планового подъёма"
	}
	if days := f.streak(lateRiser); days > 1 {
		text += " (" + strconv.Itoa(days) + "-й день подряд)"
	}
	for _, e := range f.r.Events {
		if e.Sport && e.Outcome == OutcomeMissed && e.Reason == missedInSleep {
			text += ", тренировка в " + e.From + " пропущена: пришлась на сон"
			break
		}
	}
	return finding{key: tellRise, weight: late, text: text, step: f.bedtimeStep()}, true
}

func (f reviewFacts) shortSleep() (finding, bool) {
	s := f.r.Sleep
	if s == nil || s.Cut || s.Minutes >= shortSleepMinutes {
		return finding{}, false
	}
	return finding{
		key: tellSleep, weight: int(neededSleep/time.Minute) - s.Minutes,
		text: "Сна всего " + DurationText(s.Minutes) + ": ночь началась в " + s.From,
		step: f.bedtimeStep(),
	}, true
}

func (f reviewFacts) distractions() (finding, bool) {
	d, p := f.r.DistractionMinutes, f.r.ProductiveMinutes
	if d < heavyDistraction {
		return finding{}, false
	}
	text := distractionText(f.r)
	if p > 0 && d*2 >= p*3 {
		text += ", в " + timesText(float64(d)/float64(p)) + " больше полезного времени"
	}
	if from, to := longestRun(f.classes, distractionBridge, ClassDistraction); to-from >= heavyDistraction {
		text += ". Самый длинный заход " + f.clock(from) + "–" + f.clock(to)
	}
	step := ""
	if len(f.r.TopDistractions) > 0 {
		step = f.r.TopDistractions[0].Name + " — только после двух часов полезной работы"
	}
	return finding{key: tellDistraction, weight: d, text: text, step: step}, true
}

func (f reviewFacts) longBreak() (finding, bool) {
	first, last := productiveEdges(f.classes)
	if !f.r.measured || first < 0 {
		return finding{}, false
	}
	from, to := longestGap(f.classes, first, last)
	if to-from < longBreakMinutes {
		return finding{}, false
	}
	counts := map[DayClass]int{}
	for _, c := range f.classes[from:to] {
		counts[c]++
	}
	if counts[ClassDistraction]*2 >= to-from {
		return finding{}, false
	}
	text := "Перерыв посреди работы " + f.clock(from) + "–" + f.clock(to) + ", " + DurationText(to-from)
	if f.mostlyUnknown(from, to) {
		return finding{}, false
	}
	if counts[ClassAway]*2 >= to-from {
		text += " без ноутбука и телефона"
	}
	return finding{
		key: tellBreak, weight: to - from, text: text,
		step: "перерыв не дольше часа, следующий помидор поставить до того, как встать из-за стола",
	}, true
}

func (f reviewFacts) earlyStop() (finding, bool) {
	_, last := productiveEdges(f.classes)
	if !f.r.measured || last < 0 || f.in.PlannedEnd.IsZero() || f.r.ProductiveMinutes >= f.r.TargetMinutes {
		return finding{}, false
	}
	end := f.in.PlannedEnd
	if f.in.To.Before(end) {
		end = f.in.To
	}
	left := int(end.Sub(f.in.From.Add(time.Duration(last+1)*time.Minute)) / time.Minute)
	if left < earlyStopMinutes || f.mostlyUnknown(last+1, min(last+1+left, len(f.classes))) {
		return finding{}, false
	}
	distracted := 0
	for _, c := range f.classes[last+1 : min(last+1+left, len(f.classes))] {
		if c == ClassDistraction {
			distracted++
		}
	}
	return finding{
		key: tellStop, weight: min(left-distracted, f.r.TargetMinutes-f.r.ProductiveMinutes),
		text: "После " + f.r.WorkTo + " полезной работы не было, хотя до конца дня оставалось " + DurationText(left),
		step: "второй заход за работу до " + minuteClock(f.in.From, last+1+int(time.Hour/time.Minute), f.loc) + ", хотя бы два помидора",
	}, true
}

func (f reviewFacts) slowStart() (finding, bool) {
	first, _ := productiveEdges(f.classes)
	if !f.r.measured || first < 0 || f.r.WakeSource != WakeBySleep {
		return finding{}, false
	}
	busy := 0
	for _, c := range f.classes[:first] {
		if c == ClassSport {
			busy++
		}
	}
	for _, e := range f.r.Events {
		if e.Outcome == OutcomeHappened && !e.Sport && e.From < f.r.WorkFrom {
			busy += e.Minutes
		}
	}
	if first-busy < slowStartMinutes || f.mostlyUnknown(0, first) {
		return finding{}, false
	}
	return finding{
		key: tellStart, weight: first - busy - solidFocusMinutes,
		text: "Первая работа только в " + f.r.WorkFrom + ", через " + DurationText(first) + " после подъёма",
		step: "первый помидор — в течение часа после подъёма",
	}, true
}

func (f reviewFacts) idleDay() (finding, bool) {
	if !f.r.measured || f.r.ProductiveMinutes > 0 || f.mostlyUnknown(0, len(f.classes)) {
		return finding{}, false
	}
	return finding{key: tellIdle, weight: f.r.TargetMinutes, text: "За день ни минуты полезной работы", step: "один помидор в первый час после подъёма"}, true
}

func (f reviewFacts) untouchedTasks() (finding, bool) {
	if !f.r.measured || f.r.thin() {
		return finding{}, false
	}
	type still struct {
		line EffortLine
		days int
	}
	var tasks []still
	goals := 0
	for _, e := range f.r.Efforts {
		if !e.untouched() {
			continue
		}
		t := still{line: e, days: f.untouchedDays(e.Title)}
		tasks = append(tasks, t)
		goals += e.Goal
	}
	if len(tasks) == 0 {
		return finding{}, false
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		if tasks[i].days != tasks[j].days {
			return tasks[i].days > tasks[j].days
		}
		return tasks[i].line.Goal > tasks[j].line.Goal
	})
	var stuck, fresh []string
	for _, t := range tasks {
		name := "«" + ShortText(t.line.Title, maxTaskRunes) + "»"
		if t.days > 1 {
			stuck = append(stuck, name+" ("+strconv.Itoa(t.days)+"-й день подряд)")
		} else {
			fresh = append(fresh, name)
		}
	}
	var told []string
	if len(stuck) > 0 {
		told = append(told, "Не двигаются: "+strings.Join(stuck, ", "))
	}
	if len(fresh) > 0 {
		told = append(told, "В этот день не начато: "+strings.Join(fresh, ", "))
	}
	first := tasks[0]
	step := "первым помидором — «" + first.line.Title + "»"
	if first.days >= stuckDays {
		step += ", а если задача больше не нужна, убрать её из плана"
	}
	return finding{
		key: tellTasks, weight: min(goals, untouchedGoalCap)/2 + min(first.days, untouchedStreakCap)*untouchedDayWeight,
		text: strings.Join(told, ". "), step: step,
	}, true
}

func (f reviewFacts) untouchedDays(title string) int {
	days, _ := untouchedRun(title, f.in.History)
	return days
}

func untouchedRun(title string, history []DayReport) (days int, open bool) {
	days = 1
	for _, d := range history {
		if !d.measured {
			return days, false
		}
		for _, e := range d.Efforts {
			if normalizeName(e.Title) != normalizeName(title) {
				continue
			}
			if !e.untouched() {
				return days, false
			}
			days++
		}
	}
	return days, true
}

func lateRiser(d DayReport) bool { return d.wakeLate >= lateWakeAfter }

func StreakContinues(today DayReport, history []DayReport) bool {
	if lateRiser(today) && !slices.ContainsFunc(history, func(d DayReport) bool { return !lateRiser(d) }) {
		return true
	}
	return slices.ContainsFunc(today.Efforts, func(e EffortLine) bool {
		if !e.untouched() {
			return false
		}
		_, open := untouchedRun(e.Title, history)
		return open
	})
}

func recent(history []DayReport) []DayReport {
	return history[:min(len(history), recentDays)]
}

func (f reviewFacts) mostlyUnknown(from, to int) bool {
	unknown := 0
	for _, c := range f.classes[from:to] {
		if c == ClassUnknown {
			unknown++
		}
	}
	return to > from && unknown*2 >= to-from
}

var missedWorkoutReasons = map[string]string{
	missedInSleep:   "в это время был сон",
	missedAtLaptop:  "в это время шла работа за ноутбуком",
	missedNoWorkout: "браслет ничего не записал",
	missedByAnswer:  "по твоему ответу не начиналось",
}

func (f reviewFacts) missedWorkout() (finding, bool) {
	if f.r.SportMinutes > 0 || f.r.toldDone {
		return finding{}, false
	}
	for _, e := range f.r.Events {
		reason := missedWorkoutReasons[e.Reason]
		if !e.Sport || e.Outcome != OutcomeMissed || reason == "" || e.Reason == missedInSleep && f.r.wakeLate >= lateWakeAfter {
			continue
		}
		text := "Тренировка пропущена: " + reason
		days := 0
		if last := f.in.lastTraining(f.loc); last != nil {
			text += ", последняя тренировка " + last.In(f.loc).Format("02.01")
			days = int(f.in.To.Sub(*last) / (24 * time.Hour))
		}
		step := ""
		if e.From != "" {
			step = "тренировка в " + e.From + ", до работы"
		}
		return finding{key: tellWorkout, weight: 2*solidFocusMinutes + days*lightDistraction, text: text, step: step}, true
	}
	return finding{}, false
}

func (f reviewFacts) pickups() (finding, bool) {
	if f.r.Pickups == nil || *f.r.Pickups <= manyPickups {
		return finding{}, false
	}
	return finding{
		key: tellPickups, weight: *f.r.Pickups / 4,
		text: "Телефон разблокирован " + strconv.Itoa(*f.r.Pickups) + " раз", step: "на время помидора телефон в другой комнате",
	}, true
}

func (f reviewFacts) volume() (finding, bool) {
	if !f.r.measured {
		return finding{}, false
	}
	p := f.r.ProductiveMinutes
	if p >= f.r.TargetMinutes {
		return finding{key: tellVolume, good: true, weight: p, text: "Цель по времени взята: " + DurationText(p) + " из " + DurationText(f.r.TargetMinutes)}, true
	}
	usual, days := f.usualProductive()
	if days < enoughHistory || p == 0 {
		return finding{}, false
	}
	compared := "в прошлые дни в среднем " + DurationText(usual)
	switch {
	case p-usual >= noticeableChange && p*4 >= usual*5:
		return finding{key: tellVolume, good: true, weight: p - usual, text: "Полезного времени больше обычного: " + DurationText(p) + ", " + compared}, true
	case usual-p >= noticeableChange && p*5 <= usual*3 && !f.mostlyUnknown(0, len(f.classes)):
		return finding{key: tellVolume, weight: usual - p, text: "Полезного времени меньше обычного: " + DurationText(p) + ", " + compared}, true
	}
	return finding{}, false
}

func (f reviewFacts) usualProductive() (int, int) {
	sum, days := 0, 0
	for _, d := range recent(f.in.History) {
		if d.measured {
			sum += d.ProductiveMinutes
			days++
		}
	}
	if days == 0 {
		return 0, 0
	}
	return sum / days, days
}

func (f reviewFacts) allTasks() (finding, bool) {
	if len(f.r.Efforts) == 0 {
		return finding{}, false
	}
	for _, e := range f.r.Efforts {
		if !e.Closed {
			return finding{}, false
		}
	}
	return finding{key: tellTasks, good: true, weight: manyPickups, text: "Все задачи дня закрыты"}, true
}

func (f reviewFacts) longFocus() (finding, bool) {
	best := f.r.LongestFocus
	if best.Minutes < solidFocusMinutes {
		return finding{}, false
	}
	text := "Фокус " + DurationText(best.Minutes) + " без перерыва, " + best.From + "–" + best.To
	days, record := 0, true
	for _, d := range recent(f.in.History) {
		if d.measured {
			days++
			record = record && d.LongestFocus.Minutes < best.Minutes
		}
	}
	if record && days >= enoughHistory {
		text += ", самый длинный за " + strconv.Itoa(days+1) + " дн."
	}
	return finding{key: tellFocus, good: true, weight: best.Minutes, text: text}, true
}

func (f reviewFacts) workout() (finding, bool) {
	if f.r.SportMinutes == 0 && !f.r.toldDone {
		return finding{}, false
	}
	if f.r.SportMinutes == 0 {
		return finding{key: tellWorkout, good: true, weight: solidFocusMinutes, text: toldWorkoutsText(f.r.ToldWorkouts)}, true
	}
	text := "Тренировка " + DurationText(f.r.SportMinutes)
	if len(f.r.Workouts) == 1 {
		w := f.r.Workouts[0]
		text = "Тренировка " + w.From + "–" + w.To + ", " + DurationText(w.Minutes)
	}
	if t := f.r.Training; t != nil && t.Day.cutShort() {
		step := "добрать на следующей тренировке то, что сделано не полностью"
		if absent := t.Day.absent(); len(absent) > 0 {
			step = "на следующей тренировке начать с того, чего не было: " + strings.Join(absent, ", ")
		}
		return finding{
			key: tellWorkout, weight: solidFocusMinutes, step: step,
			text: text + ", неполная: " + strconv.Itoa(t.Day.Done) + " из " + texts.Count(t.Day.Planned, "подхода", "подходов", "подходов"),
		}, true
	}
	return finding{key: tellWorkout, good: true, weight: solidFocusMinutes, text: text}, true
}

func (f reviewFacts) goodSleep() (finding, bool) {
	s := f.r.Sleep
	if s == nil || s.Cut || s.Minutes < goodSleepMinutes || f.r.wakeLate >= lateWakeAfter {
		return finding{}, false
	}
	return finding{key: tellSleep, good: true, weight: heavyDistraction, text: "Подъём по плану, сон " + DurationText(s.Minutes)}, true
}

func (f reviewFacts) littleDistraction() (finding, bool) {
	if f.r.Preliminary || f.r.DistractionMinutes > lightDistraction || f.r.ProductiveMinutes == 0 {
		return finding{}, false
	}
	text := "Отвлечений почти не было"
	if f.r.DistractionMinutes >= distractionBridge {
		text = "Отвлечений всего " + DurationText(f.r.DistractionMinutes)
	}
	return finding{key: tellDistraction, good: true, weight: lightDistraction, text: text}, true
}

func (f reviewFacts) streak(same func(DayReport) bool) int {
	days := 1
	for _, d := range f.in.History {
		if !same(d) {
			break
		}
		days++
	}
	return days
}

func (f reviewFacts) clock(minute int) string {
	return minuteClock(f.in.From, minute, f.loc)
}

func distractionText(r DayReport) string {
	var names []string
	for _, it := range r.TopDistractions {
		if it.Minutes >= worthNaming && len(names) < reviewNamesPerPoint {
			names = append(names, ShortText(it.Name, maxLabelRunes)+" "+DurationText(it.Minutes))
		}
	}
	switch {
	case len(names) == 0:
		return "Отвлечения " + DurationText(r.DistractionMinutes)
	case len(names) == 1 && absInt(r.TopDistractions[0].Minutes-r.DistractionMinutes) < worthNaming:
		return "Отвлечения: " + names[0]
	}
	return "Отвлечения " + DurationText(r.DistractionMinutes) + " (" + strings.Join(names, ", ") + ")"
}

func longestRun(classes []DayClass, bridge int, want DayClass) (int, int) {
	bestFrom, bestTo, from, last := 0, 0, -1, -1
	for i, c := range classes {
		if c != want {
			continue
		}
		if from < 0 || i-last-1 > bridge {
			from = i
		}
		last = i
		if last+1-from > bestTo-bestFrom {
			bestFrom, bestTo = from, last+1
		}
	}
	return bestFrom, bestTo
}

func longestGap(classes []DayClass, first, last int) (int, int) {
	bestFrom, bestTo, from := 0, 0, -1
	for i := first; i <= last; i++ {
		if classes[i] == ClassProductive || classes[i] == ClassSport {
			from = -1
			continue
		}
		if from < 0 {
			from = i
		}
		if i+1-from > bestTo-bestFrom {
			bestFrom, bestTo = from, i+1
		}
	}
	return bestFrom, bestTo
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
