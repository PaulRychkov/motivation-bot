package tools

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	regularityPoints = 40
	ownDayPoints     = 40
	madeUpPoints     = 20
	missPenalty      = 5
	scoredDaysLeast  = 7
	scoredKnownLeast = 2
	fullShare        = 0.8
	fullDaysMost     = 5
)

type gymTask struct {
	rule
	MeasuredBy string `json:"measured_by"`
}

func (t gymTask) daysAWeek() float64 {
	every, listed := 1, 0
	if p := t.RecurrenceParams; p != nil {
		listed = len(p.Days)
		if p.N != nil && *p.N > 0 {
			every = *p.N
		}
	}
	switch t.RecurrenceKind {
	case "daily":
		return weekLength
	case "weekdays":
		return 5
	case "weekends":
		return 2
	case "days_of_week":
		return float64(listed)
	case "every_n_days":
		return weekLength / float64(every)
	case "every_n_weeks":
		return float64(max(1, listed)) / float64(every)
	}
	return 0
}

func (w *Wellness) gymTask(ctx context.Context) (found gymTask) {
	var tasks []gymTask
	if w.read(ctx, "/tasks", nil, &tasks) != nil {
		return found
	}
	for _, t := range tasks {
		if t.IsActive && t.MeasuredBy == logic.MeasuredByWorkout && t.daysAWeek() > found.daysAWeek() {
			found = t
		}
	}
	return found
}

type cycleProgram struct {
	tasksclient.Program
	Schedule struct {
		Mode     string `json:"mode"`
		Weekdays []int  `json:"weekdays"`
	} `json:"schedule"`
	id string
}

type volume struct {
	name    string
	sets    int
	unnamed bool
}

type shortfall struct {
	name         string
	sets, madeUp int
	covered      bool
	pending      string
	covering     string
}

type cycleTraining struct {
	date, title    string
	known          bool
	plan           []volume
	planned, owned int
	missing        []shortfall
	extra          []volume
	unnamed        []string
}

func named(list []volume, name string) int {
	return slices.IndexFunc(list, func(v volume) bool { return tasksclient.SameName(v.name, name) })
}

func doneVolumes(groups []tasksclient.DoneGroup) []volume {
	var out []volume
	for _, g := range groups {
		if g.Skipped {
			continue
		}
		at := named(out, g.Name)
		if at < 0 {
			at, out = len(out), append(out, volume{name: g.Name})
		}
		out[at].sets += g.Sets
		out[at].unnamed = out[at].unnamed || g.Sets == 0
	}
	return out
}

func (p cycleProgram) dayOf(d trainingDay) int {
	if d.programDay != nil && d.programID == p.id && *d.programDay >= 0 && *d.programDay < len(p.Days) {
		return *d.programDay
	}
	best, most := -1, 0
	done := doneVolumes(d.groups)
	for i, day := range p.Days {
		fits := 0
		for _, g := range day.Groups {
			if named(done, g.Name) >= 0 {
				fits++
			}
		}
		if fits > most {
			best, most = i, fits
		}
	}
	return best
}

func (p cycleProgram) training(date string, d trainingDay) cycleTraining {
	t := cycleTraining{date: date, known: d.detailed}
	if !t.known {
		return t
	}
	done := doneVolumes(d.groups)
	if index := p.dayOf(d); index >= 0 {
		t.title = p.Days[index].Title
		for _, g := range p.Days[index].Groups {
			want := g.Sets
			for _, recorded := range d.groups {
				if tasksclient.SameName(recorded.Name, g.Name) && recorded.PlannedSets > 0 {
					want = recorded.PlannedSets
				}
			}
			at := named(done, g.Name)
			if at < 0 {
				t.plan = append(t.plan, volume{name: g.Name, sets: want})
				t.planned += max(want, 1)
				t.missing = append(t.missing, shortfall{name: g.Name, sets: want})
				continue
			}
			got := done[at]
			done = slices.Delete(done, at, at+1)
			if got.unnamed {
				t.unnamed = append(t.unnamed, g.Name)
				continue
			}
			t.plan = append(t.plan, volume{name: g.Name, sets: want})
			t.planned += max(want, 1)
			t.owned += min(got.sets, max(want, 1))
			switch {
			case got.sets < want:
				t.missing = append(t.missing, shortfall{name: g.Name, sets: want - got.sets})
			case got.sets > want && want > 0:
				t.extra = append(t.extra, volume{name: g.Name, sets: got.sets - want})
			}
		}
	}
	t.extra = append(t.extra, done...)
	return t
}

func (t *cycleTraining) spare(name string, sets int) (int, bool) {
	at := named(t.extra, name)
	if at < 0 {
		return 0, false
	}
	taken := sets
	if !t.extra[at].unnamed {
		taken = min(sets, t.extra[at].sets)
		t.extra[at].sets -= taken
	}
	covered := taken >= sets
	if t.extra[at].unnamed || t.extra[at].sets == 0 {
		t.extra = slices.Delete(t.extra, at, at+1)
	}
	return taken, covered
}

func (p cycleProgram) trainings(log trainingLog, today string) []cycleTraining {
	var out []cycleTraining
	for _, date := range log.trained("", today) {
		out = append(out, p.training(date, *log.days[date]))
	}
	for i := range out {
		for j := range out[i].missing {
			gap := &out[i].missing[j]
			switch {
			case i+1 == len(out):
				gap.pending = "следующей тренировки ещё не было"
			case !out[i+1].known:
				gap.pending = "состав следующей неизвестен"
			default:
				gap.madeUp, gap.covered = out[i+1].spare(gap.name, gap.sets)
				gap.covering = out[i+1].date
			}
		}
	}
	return out
}

func within(all []cycleTraining, from, to string) []cycleTraining {
	var out []cycleTraining
	for _, t := range all {
		if t.date >= from && t.date <= to {
			out = append(out, t)
		}
	}
	return out
}

func (l trainingLog) trainedOn(date time.Time) bool {
	day := l.days[date.Format(isoDay)]
	return day != nil && day.trained()
}

func cycleVolume(trainings []cycleTraining) string {
	var order []string
	need, got := map[string]int{}, map[string]int{}
	unknown := 0
	for _, t := range trainings {
		if !t.known {
			unknown++
		}
		if t.title == "" {
			continue
		}
		for _, v := range t.plan {
			if !slices.Contains(order, v.name) {
				order = append(order, v.name)
			}
			need[v.name] += v.sets
			got[v.name] += v.sets
		}
		for _, gap := range t.missing {
			got[gap.name] -= gap.sets - gap.madeUp
		}
	}
	var words []string
	for _, name := range order {
		if need[name] > 0 {
			words = append(words, fmt.Sprintf("%s %d из %d", name, got[name], need[name]))
		}
	}
	text := " Сравнить подходы с кругом нечем: состав тренировок по программе не записан."
	if len(words) > 0 {
		text = " Подходы против того, что требовали эти дни круга: " + strings.Join(words, ", ") + "."
	}
	if unknown > 0 && len(words) > 0 {
		text += " Тренировок без состава: " + strconv.Itoa(unknown) + " — в этот счёт не входят."
	}
	return text
}

func (g shortfall) words() string {
	if g.sets == 0 {
		return g.name
	}
	return fmt.Sprintf("%s %d подх.", g.name, g.sets)
}

func (g shortfall) outcome() string {
	switch {
	case g.covered:
		return "доделано " + shortDay(g.covering)
	case g.pending != "":
		return g.pending
	case g.madeUp > 0:
		return fmt.Sprintf("доделано только %d, %s", g.madeUp, shortDay(g.covering))
	}
	return "не доделано"
}

func missingWords(gaps []shortfall) string {
	var outcomes []string
	byOutcome := map[string][]string{}
	for _, g := range gaps {
		if byOutcome[g.outcome()] == nil {
			outcomes = append(outcomes, g.outcome())
		}
		byOutcome[g.outcome()] = append(byOutcome[g.outcome()], g.words())
	}
	var parts []string
	for _, outcome := range outcomes {
		parts = append(parts, strings.Join(byOutcome[outcome], ", ")+" ("+outcome+")")
	}
	return strings.Join(parts, ", ")
}

func (t cycleTraining) words() string {
	var facts []string
	switch {
	case t.title == "":
		facts = append(facts, "не по дням программы")
	case len(t.missing) == 0 && len(t.unnamed) == 0:
		facts = append(facts, "выполнен целиком")
	case len(t.missing) == 0:
		facts = append(facts, "все группы были")
	default:
		facts = append(facts, "не хватило: "+missingWords(t.missing))
	}
	if len(t.unnamed) > 0 {
		facts = append(facts, "подходы не названы: "+strings.Join(t.unnamed, ", "))
	}
	var extra []string
	for _, v := range t.extra {
		if v.sets > 0 {
			extra = append(extra, fmt.Sprintf("%s %d", v.name, v.sets))
		} else {
			extra = append(extra, v.name)
		}
	}
	if len(extra) > 0 {
		facts = append(facts, "сверх: "+strings.Join(extra, ", "))
	}
	text := shortDay(t.date)
	if t.title != "" {
		text += " «" + t.title + "»"
	}
	return text + ": " + strings.Join(facts, "; ")
}

func cycleReport(trainings []cycleTraining) string {
	var b strings.Builder
	var unknown []string
	for _, t := range trainings {
		if !t.known {
			unknown = append(unknown, shortDay(t.date))
			continue
		}
		b.WriteString("- " + t.words() + "\n")
	}
	if len(unknown) > 0 {
		b.WriteString("- Состав неизвестен, выполнение не оценить (это не пропуск): " + strings.Join(unknown, ", ") + "\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "Программа по кругу, по тренировкам за период:\n" + b.String()
}

func dataDays(log trainingLog, from, to time.Time) []time.Time {
	silent := map[string]bool{}
	for _, date := range slices.Sorted(maps.Keys(log.days)) {
		day := log.days[date]
		silent[date] = !day.worn && !day.skipped && day.record == nil && day.measured == nil
	}
	var out []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		if quiet, known := silent[d.Format(isoDay)]; known && !quiet {
			out = append(out, d)
		}
	}
	return out
}

func (p cycleProgram) expected(days []time.Time, task gymTask) (float64, string) {
	if often := task.daysAWeek(); often > 0 {
		full := min(fullShare*often, fullDaysMost)
		due := full * float64(len(days)) / weekLength
		return due, fmt.Sprintf("сравнено с задачей «%s» (дней в неделю: %s): полный балл от %s в неделю, за %d дней с данными это %s",
			task.Title, figure(tenths(often)), figure(tenths(full)), len(days), figure(tenths(due)))
	}
	if len(p.Schedule.Weekdays) == 0 {
		due := float64(len(p.Days)*len(days)) / weekLength
		return due, fmt.Sprintf("круг из %d дней раз в неделю за %d дней с данными — %s", len(p.Days), len(days), figure(tenths(due)))
	}
	due := 0
	for _, d := range days {
		if slices.Contains(p.Schedule.Weekdays, int(d.Weekday()+6)%weekLength+1) {
			due++
		}
	}
	return float64(due), fmt.Sprintf("по дням недели программы за %d дней с данными — %d", len(days), due)
}

func tenths(v float64) float64 { return math.Round(v*10) / 10 }

func (p cycleProgram) score(log trainingLog, trainings []cycleTraining, task gymTask, from, to, today time.Time) string {
	const none = "Балла за тренировки нет: "
	if log.blind {
		return none + "данные браслета не прочитались, пропуски от неизвестного не отличить.\n"
	}
	if !to.Before(today) && !log.trainedOn(today) {
		to = today.AddDate(0, 0, -1)
	}
	days := dataDays(log, from, to)
	if len(days) < scoredDaysLeast {
		return none + fmt.Sprintf("дней с данными %d, нужно не меньше %d.\n", len(days), scoredDaysLeast)
	}
	first, final := days[0].Format(isoDay), to.Format(isoDay)
	counted, known, planned, owned := 0, 0, 0, 0
	var lost, waiting []string
	for _, t := range within(trainings, first, final) {
		if !t.known || t.title != "" || task.daysAWeek() > 0 {
			counted++
		}
		if t.title == "" || t.planned == 0 {
			continue
		}
		known++
		planned, owned = planned+t.planned, owned+t.owned
		for _, gap := range t.missing {
			switch {
			case gap.pending != "":
				waiting = append(waiting, gap.name+" "+shortDay(t.date))
			case !gap.covered:
				lost = append(lost, gap.name+" "+shortDay(t.date))
			}
		}
	}
	due, comparedWith := p.expected(days, task)
	if known < scoredKnownLeast || due <= 0 {
		return none + fmt.Sprintf("тренировок по программе с известным составом %d, нужно не меньше %d.\n", known, scoredKnownLeast)
	}
	misses := "все пропуски доделаны или их не было"
	if len(lost) > 0 {
		misses = "не доделано: " + strings.Join(lost, ", ")
	}
	if len(waiting) > 0 {
		misses += "; не засчитано в вину, пока неизвестно: " + strings.Join(waiting, ", ")
	}
	parts := []scorePart{
		{Title: "Регулярность", Max: regularityPoints, Points: math.Round(regularityPoints * min(1, float64(counted)/due)),
			Note: fmt.Sprintf("тренировок %d; %s", counted, comparedWith)},
		{Title: "Полнота дней программы", Max: ownDayPoints, Points: math.Round(ownDayPoints * float64(owned) / float64(planned)),
			Note: fmt.Sprintf("в свой день %d из %d подходов по %d тренировкам с известным составом", owned, planned, known)},
		{Title: "Пропуски без возмещения", Max: madeUpPoints, Points: float64(max(0, madeUpPoints-missPenalty*len(lost))), Note: misses},
	}
	total := 0.0
	for _, part := range parts {
		total += part.Points
	}
	return fmt.Sprintf("Балл за тренировки %s–%s, %s\n", days[0].Format("02.01"), to.Format("02.01"), scoreText(&total, parts))
}
