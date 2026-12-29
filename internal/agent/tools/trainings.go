package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	trainingPeriod  = 30
	trainingLongest = 366
	journalWindow   = 30
	weekLength      = 7
	bandSource      = "браслет"
)

func (w *Wellness) WithBand(core *coreclient.Client, chatID int64) *Wellness {
	if core != nil {
		w.journal = func(ctx context.Context, q models.JournalQuery) (models.Journal, error) {
			return core.Journal(ctx, chatID, q)
		}
	}
	return w
}

type trainingDay struct {
	record, measured  *tasksclient.Record
	detailed, skipped bool
	worn, walked      bool
	band              []string
	groups            []tasksclient.DoneGroup
	programID         string
	programDay        *int
}

func (d trainingDay) trained() bool {
	if d.record != nil {
		return true
	}
	return !d.skipped && (len(d.band) > 0 || d.measured != nil && !d.walked)
}

type trainingLog struct {
	days  map[string]*trainingDay
	blind bool
}

func (l trainingLog) day(date string) *trainingDay {
	if l.days[date] == nil {
		l.days[date] = &trainingDay{}
	}
	return l.days[date]
}

func (l trainingLog) trained(from, to string) []string {
	var out []string
	for _, date := range slices.Sorted(maps.Keys(l.days)) {
		if date >= from && date <= to && l.days[date].trained() {
			out = append(out, date)
		}
	}
	return out
}

func (w *Wellness) trainings(ctx context.Context, from, to time.Time) (trainingLog, error) {
	log := trainingLog{days: map[string]*trainingDay{}}
	records, err := w.tasks.Records(ctx, tasksclient.RecordWorkout, from.Format(isoDay), to.Format(isoDay))
	if err != nil {
		return log, err
	}
	for _, r := range records {
		var done tasksclient.Workout
		if json.Unmarshal(r.Data, &done) != nil {
			continue
		}
		day := log.day(r.Date)
		switch {
		case done.Status == tasksclient.WorkoutSkipped:
			day.skipped = true
		case done.Status == tasksclient.WorkoutMeasured && len(done.Groups) == 0:
			day.measured = &r
		default:
			day.record = &r
			day.groups = append(day.groups, done.Groups...)
			if done.ProgramDay != nil {
				day.programID, day.programDay = done.ProgramID, done.ProgramDay
			}
			day.detailed = day.detailed || slices.ContainsFunc(done.Groups, func(g tasksclient.DoneGroup) bool { return !g.Skipped })
		}
	}
	log.blind = w.addBand(ctx, log, from, to) != nil
	return log, nil
}

func (w *Wellness) addBand(ctx context.Context, log trainingLog, from, to time.Time) error {
	entries, err := w.bandEntries(ctx, []string{logic.JournalSleep, logic.JournalWorkout}, from, to)
	for _, e := range entries {
		log.addSeen(e, w.now().Location())
	}
	return err
}

func (w *Wellness) bandEntries(ctx context.Context, kinds []string, from, to time.Time) ([]models.JournalEntry, error) {
	if w.journal == nil {
		return nil, errors.New("данные браслета не подключены")
	}
	var out []models.JournalEntry
	seen := map[string]bool{}
	loc := w.now().Location()
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc)
	if now := w.now(); end.After(now) {
		end = now
	}
	for ; start.Before(end); start = start.AddDate(0, 0, journalWindow) {
		until := start.AddDate(0, 0, journalWindow)
		if until.After(end) {
			until = end
		}
		journal, err := w.journal(ctx, models.JournalQuery{Kinds: kinds, From: start, To: until})
		if err != nil {
			return out, err
		}
		if len(journal.Missing) > 0 {
			return out, errors.New(strings.Join(journal.Missing, "; "))
		}
		for _, e := range journal.Entries {
			key := e.Kind + e.Source + e.At.String()
			if strings.HasPrefix(e.Source, bandSource) && e.End != nil && !seen[key] {
				seen[key] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func (l trainingLog) addSeen(e models.JournalEntry, loc *time.Location) {
	if e.Kind == logic.JournalSleep {
		l.day(e.End.In(loc).Format(isoDay)).worn = true
		return
	}
	day := l.day(e.At.In(loc).Format(isoDay))
	day.worn = true
	if !logic.TrainingSession(logic.HealthSession{Kind: logic.PhoneWorkout, Exercise: e.Exercise}) {
		day.walked = true
		return
	}
	seen := e.At.In(loc).Format("15:04") + "–" + e.End.In(loc).Format("15:04") + " " + strings.TrimPrefix(e.Title, "Тренировка: ")
	if !slices.Contains(day.band, seen) {
		day.band = append(day.band, seen)
	}
}

func (l trainingLog) line(date string, loc *time.Location) string {
	day := l.days[date]
	if day.record != nil {
		return workoutLine(*day.record, loc)
	}
	seen := strings.Join(day.band, ", ")
	if seen == "" {
		seen = workoutStatuses[tasksclient.WorkoutMeasured]
		return dayWords(date) + " " + seen
	}
	return dayWords(date) + " " + seen + ", только браслет: что делал — не записано"
}

func shortDay(date string) string {
	d, err := time.Parse(isoDay, date)
	if err != nil {
		return date
	}
	return d.Format("02.01")
}

func (l trainingLog) silent(from, to time.Time) []string {
	var out []string
	var first, last time.Time
	flush := func() {
		switch {
		case first.IsZero():
		case first.Equal(last):
			out = append(out, first.Format("02.01"))
		default:
			out = append(out, first.Format("02.01")+"–"+last.Format("02.01"))
		}
		first = time.Time{}
	}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		day := l.days[d.Format(isoDay)]
		if day != nil && (day.worn || day.skipped || day.record != nil || day.measured != nil) {
			flush()
			continue
		}
		if first.IsZero() {
			first = d
		}
		last = d
	}
	flush()
	return out
}

func (l trainingLog) report(from, to, today time.Time, loc *time.Location) string {
	first, final := from.Format(isoDay), to.Format(isoDay)
	dates := l.trained(first, final)
	var detailed, unknown, skipped []string
	for _, date := range dates {
		switch day := l.days[date]; {
		case day.detailed:
			detailed = append(detailed, shortDay(date))
		case day.record != nil:
			unknown = append(unknown, shortDay(date)+" (с его слов, что делал — не назвал)")
		case len(day.band) > 0:
			unknown = append(unknown, shortDay(date)+" (только браслет: "+strings.Join(day.band, ", ")+")")
		default:
			unknown = append(unknown, shortDay(date)+" (только браслет)")
		}
	}
	for _, date := range slices.Sorted(maps.Keys(l.days)) {
		if day := l.days[date]; date >= first && date <= final && day.skipped && !day.trained() {
			skipped = append(skipped, shortDay(date))
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Тренировки с %s по %s (записи и браслет), дней с тренировкой: %d.\n", from.Format("02.01"), to.Format("02.01"), len(dates))
	for _, group := range []struct {
		title string
		days  []string
	}{{"Состав записан", detailed}, {"Состав неизвестен", unknown}} {
		if len(group.days) > 0 {
			b.WriteString("- " + group.title + " (" + strconv.Itoa(len(group.days)) + "): " + strings.Join(group.days, ", ") + "\n")
		}
	}
	if len(skipped) > 0 {
		b.WriteString("- Не было, с его слов: " + strings.Join(skipped, ", ") + "\n")
	}
	if l.blind {
		b.WriteString("- Данные браслета сейчас не прочитались: посчитано только по записям.\n")
	} else {
		ended := to
		if !ended.Before(today) {
			ended = today.AddDate(0, 0, -1)
		}
		if gaps := l.silent(from, ended); len(gaps) > 0 {
			b.WriteString("- Ни данных браслета, ни записи: " + strings.Join(gaps, ", ") + " — была ли тогда тренировка, неизвестно.\n")
		}
	}
	if len(dates) > 0 {
		b.WriteString("Последняя тренировка: " + l.line(dates[len(dates)-1], loc) + "\n")
	}
	return b.String()
}

func (w *Wellness) livedDay() time.Time {
	day, _ := time.Parse(isoDay, w.today().Format(isoDay))
	return day
}

func (w *Wellness) period(from, to string, days int) (time.Time, time.Time, error) {
	end := w.livedDay()
	if strings.TrimSpace(to) != "" {
		date, err := parsePastDay(to, w.today())
		if err != nil {
			return end, end, err
		}
		end, _ = time.Parse(isoDay, date)
	}
	start := end.AddDate(0, 0, 1-days)
	if strings.TrimSpace(from) != "" {
		date, err := parsePastDay(from, w.today())
		if err != nil {
			return end, end, err
		}
		start, _ = time.Parse(isoDay, date)
	}
	if start.After(end) {
		return start, end, fmt.Errorf("from %s позже to %s", start.Format(isoDay), end.Format(isoDay))
	}
	if least := end.AddDate(0, 0, 1-trainingLongest); start.Before(least) {
		start = least
	}
	return start, end, nil
}
