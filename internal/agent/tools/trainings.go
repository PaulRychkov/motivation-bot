package tools

import (
	"context"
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
	toldLookback    = 14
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

type trainingLog struct {
	days  map[string]*logic.TrainingDay
	told  map[string]string
	blind bool
}

func (l trainingLog) day(date string) *logic.TrainingDay {
	if l.days[date] == nil {
		l.days[date] = &logic.TrainingDay{}
	}
	return l.days[date]
}

func (l trainingLog) trained(from, to string) []string {
	var out []string
	for _, date := range slices.Sorted(maps.Keys(l.days)) {
		if date >= from && date <= to && l.days[date].Trained() {
			out = append(out, date)
		}
	}
	return out
}

func (w *Wellness) trainings(ctx context.Context, from, to time.Time) (trainingLog, error) {
	log := trainingLog{days: map[string]*logic.TrainingDay{}, told: map[string]string{}}
	records, err := w.tasks.Records(ctx, tasksclient.RecordWorkout, from.Format(isoDay), to.Format(isoDay))
	if err != nil {
		return log, err
	}
	for _, r := range records {
		log.day(r.Date).AddRecord(r)
	}
	log.blind = w.addBand(ctx, log, from, to) != nil
	if !log.blind {
		w.addTold(ctx, log, from, to)
	}
	return log, nil
}

func (w *Wellness) addTold(ctx context.Context, log trainingLog, from, to time.Time) {
	if recent := to.AddDate(0, 0, 1-toldLookback); from.Before(recent) {
		from = recent
	}
	silent := log.silentDays(from, to)
	if len(silent) == 0 {
		return
	}
	loc := w.now().Location()
	events, err := w.journalEntries(ctx, []string{logic.JournalEvent}, silent[0], silent[len(silent)-1], func(e models.JournalEntry) bool {
		return logic.ToldEvent(e) && logic.IsSportTitle(e.Title)
	})
	if err != nil {
		return
	}
	for _, e := range events {
		date := e.At.In(loc).Format(isoDay)
		if log.told[date] == "" {
			log.told[date] = e.Title + " " + e.At.In(loc).Format("15:04") + "–" + e.End.In(loc).Format("15:04")
		}
	}
}

func (w *Wellness) addBand(ctx context.Context, log trainingLog, from, to time.Time) error {
	entries, err := w.bandEntries(ctx, []string{logic.JournalSleep, logic.JournalWorkout}, from, to)
	for _, e := range entries {
		log.addSeen(e, w.now().Location())
	}
	return err
}

func (w *Wellness) bandEntries(ctx context.Context, kinds []string, from, to time.Time) ([]models.JournalEntry, error) {
	return w.journalEntries(ctx, kinds, from, to, func(e models.JournalEntry) bool { return strings.HasPrefix(e.Source, bandSource) })
}

func (w *Wellness) journalEntries(ctx context.Context, kinds []string, from, to time.Time, wanted func(models.JournalEntry) bool) ([]models.JournalEntry, error) {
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
			if e.End != nil && !seen[key] && wanted(e) {
				seen[key] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func (l trainingLog) addSeen(e models.JournalEntry, loc *time.Location) {
	if e.Kind == logic.JournalSleep {
		l.day(e.End.In(loc).Format(isoDay)).Worn = true
		return
	}
	seen := e.At.In(loc).Format("15:04") + "–" + e.End.In(loc).Format("15:04") + " " + strings.TrimPrefix(e.Title, "Тренировка: ")
	l.day(e.At.In(loc).Format(isoDay)).AddBandWorkout(e.Exercise, seen)
}

func (l trainingLog) line(date string, loc *time.Location) string {
	day := l.days[date]
	if day.Record != nil {
		return workoutLine(*day.Record, loc)
	}
	seen := strings.Join(day.Band, ", ")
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

func (l trainingLog) silentDays(from, to time.Time) []time.Time {
	var out []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		day := l.days[d.Format(isoDay)]
		if day == nil || !day.Worn && !day.Skipped && day.Record == nil && day.Measured == nil {
			out = append(out, d)
		}
	}
	return out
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
	for _, d := range l.silentDays(from, to) {
		if l.told[d.Format(isoDay)] != "" {
			continue
		}
		if !last.IsZero() && !last.AddDate(0, 0, 1).Equal(d) {
			flush()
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
		case day.Detailed:
			detailed = append(detailed, shortDay(date))
		case day.Record != nil:
			unknown = append(unknown, shortDay(date)+" (с его слов, что делал — не назвал)")
		case len(day.Band) > 0:
			unknown = append(unknown, shortDay(date)+" (только браслет: "+strings.Join(day.Band, ", ")+")")
		default:
			unknown = append(unknown, shortDay(date)+" (только браслет)")
		}
	}
	for _, date := range slices.Sorted(maps.Keys(l.days)) {
		if day := l.days[date]; date >= first && date <= final && day.Skipped && !day.Trained() {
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
		var told []string
		for _, date := range slices.Sorted(maps.Keys(l.told)) {
			if date >= first && date <= final {
				told = append(told, shortDay(date)+" ("+l.told[date]+")")
			}
		}
		if len(told) > 0 {
			b.WriteString("- Сам подтвердил, что был, но ни браслета, ни записи о составе нет, в счёт дней не вошло: " + strings.Join(told, ", ") + "\n")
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
