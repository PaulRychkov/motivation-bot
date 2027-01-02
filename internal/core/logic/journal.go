package logic

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	JournalSleep    = "sleep"
	JournalWorkout  = "workout"
	JournalEvent    = "event"
	JournalPomodoro = "pomodoro"
	JournalLaptop   = "laptop"
	JournalPhone    = "phone"
	JournalMedia    = "media"
	JournalTask     = "task"
	JournalMessage  = "message"
	JournalMeal     = "meal"
	JournalBody     = "body"

	journalMergeGap = 3 * time.Minute
	journalMinSpan  = time.Minute
	phoneAppsShown  = 4
	sessionOpenFor  = 3 * time.Hour
)

var JournalKinds = []string{
	JournalSleep, JournalWorkout, JournalEvent, JournalPomodoro, JournalLaptop, JournalPhone,
	JournalMedia, JournalTask, JournalMessage, JournalMeal, JournalBody,
}

var journalSources = map[string]string{
	PhaseSourceConfirmed: "со слов Павла",
	PhaseSourceWorkout:   "по браслету",
	PhaseSourceChain:     "расчёт от соседнего события, не измерено",
	PhaseSourceAssumed:   "было, по словам Павла; время по плану, он его не называл",
	PhaseSourceEndOnly:   "конец со слов Павла; начало по плану, он его не называл",
}

func ToldEvent(e models.JournalEntry) bool {
	if e.Kind != JournalEvent {
		return false
	}
	for _, source := range []string{PhaseSourceConfirmed, PhaseSourceAssumed, PhaseSourceEndOnly} {
		if e.Source == journalSources[source] {
			return true
		}
	}
	return false
}

var laptopKindTitles = map[string]string{
	laptopKindUseful:    "по плану",
	laptopKindUnplanned: "полезное вне плана",
	laptopKindRemote:    "удалённая работа",
	laptopKindRest:      "отдых",
}

type JournalSession struct {
	Kind           string
	Title          string
	Start          time.Time
	End            *time.Time
	PlannedSeconds int
	WorkedSeconds  *int
	Outcome        string
}

type JournalInput struct {
	From     time.Time
	To       time.Time
	Now      time.Time
	Health   []HealthSession
	Phases   []RealizedPhase
	Laptop   []LaptopSpan
	Phone    []PhoneAppInterval
	Media    []PhoneMediaInterval
	Sessions []JournalSession
	Extra    []models.JournalEntry
}

func BuildJournal(in JournalInput) []models.JournalEntry {
	out := []models.JournalEntry{}
	add := func(entries ...models.JournalEntry) {
		for _, e := range entries {
			if !e.At.Before(in.To) || (e.End != nil && !e.End.After(in.From)) || (e.End == nil && !e.Open && e.At.Before(in.From)) {
				continue
			}
			out = append(out, e)
		}
	}
	for _, s := range in.Health {
		add(healthEntry(s))
	}
	for _, p := range in.Phases {
		add(phaseEntry(p))
	}
	add(laptopEntries(in.Laptop)...)
	add(phoneEntries(in.Phone)...)
	for _, m := range in.Media {
		if m.End.Sub(m.Start) < journalMinSpan {
			continue
		}
		add(models.JournalEntry{
			Kind: JournalMedia, At: m.Start, End: ptrTime(m.End), Source: "телефон",
			Title: joinNonEmpty(": ", m.Label, joinNonEmpty(" — ", m.Artist, m.Title)),
		})
	}
	for _, s := range in.Sessions {
		add(sessionEntry(s, in.Now))
	}
	add(in.Extra...)
	SortJournal(out)
	return out
}

func SortJournal(entries []models.JournalEntry) {
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].At.Before(entries[j].At) })
}

func ptrTime(t time.Time) *time.Time { return &t }

func phaseEntry(p RealizedPhase) models.JournalEntry {
	e := models.JournalEntry{Kind: JournalEvent, At: p.Start, Title: p.Title, Source: journalSources[p.Source], Open: p.Open}
	if !p.Open {
		e.End = ptrTime(p.End)
	}
	return e
}

func healthEntry(s HealthSession) models.JournalEntry {
	e := models.JournalEntry{At: s.Start, End: ptrTime(s.End), Source: "браслет, " + s.Source}
	if s.Kind != PhoneSleep {
		e.Kind, e.Title, e.Exercise = JournalWorkout, "Тренировка: "+ExerciseTitle(s.Exercise), s.Exercise
		e.Detail = s.Measured.words()
		return e
	}
	line := sleepLine(s, time.UTC)
	e.Kind, e.Title = JournalSleep, "Сон"
	e.Sleep = &models.SleepFigures{Asleep: line.Minutes, Deep: line.DeepMinutes, Light: line.LightMinutes, Rem: line.RemMinutes, Awake: line.AwakeMinutes, Cut: s.Cut}
	if s.Cut {
		if !s.AwakeAt.IsZero() {
			e.Sleep.AwakeAt = ptrTime(s.AwakeAt)
		}
		e.Detail = "браслет передал начало ночи, настоящий конец сна неизвестен"
		return e
	}
	e.Detail = "спал " + MinutesWords(line.Minutes)
	if len(s.Stages) > 0 {
		e.Detail += fmt.Sprintf(": глубокий %d мин, лёгкий %d мин, быстрый %d мин, без сна %d мин",
			line.DeepMinutes, line.LightMinutes, line.RemMinutes, line.AwakeMinutes)
	}
	return e
}

func laptopEntries(spans []LaptopSpan) []models.JournalEntry {
	var out []models.JournalEntry
	for _, s := range spans {
		title := laptopSpanLabel(s)
		if kind := laptopKindTitles[s.Kind]; kind != "" {
			title += " (" + kind + ")"
		}
		if n := len(out); n > 0 && out[n-1].Title == title && s.Start.Sub(*out[n-1].End) <= journalMergeGap {
			out[n-1].End = ptrTime(s.End)
			continue
		}
		out = append(out, models.JournalEntry{
			Kind: JournalLaptop, At: s.Start, End: ptrTime(s.End), Title: title, Detail: ShortText(s.Title, 90), Source: "ноутбук",
		})
	}
	kept := out[:0]
	for _, e := range out {
		if e.End.Sub(e.At) >= journalMinSpan {
			kept = append(kept, e)
		}
	}
	return kept
}

func phoneEntries(apps []PhoneAppInterval) []models.JournalEntry {
	var out []models.JournalEntry
	var seconds map[string]int
	var from, to time.Time
	flush := func() {
		if seconds != nil && to.Sub(from) >= journalMinSpan {
			out = append(out, models.JournalEntry{Kind: JournalPhone, At: from, End: ptrTime(to), Title: "Телефон: " + appsWords(seconds), Source: "телефон"})
		}
		seconds = nil
	}
	for _, a := range apps {
		if seconds != nil && a.Start.Sub(to) > journalMergeGap {
			flush()
		}
		if seconds == nil {
			seconds, from, to = map[string]int{}, a.Start, a.End
		}
		seconds[firstString(a.Label, a.Package)] += a.Seconds
		if a.End.After(to) {
			to = a.End
		}
	}
	flush()
	return out
}

func appsWords(seconds map[string]int) string {
	names := make([]string, 0, len(seconds))
	for name := range seconds {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if seconds[names[i]] != seconds[names[j]] {
			return seconds[names[i]] > seconds[names[j]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, 0, phoneAppsShown+1)
	for i, name := range names {
		if i == phoneAppsShown {
			parts = append(parts, fmt.Sprintf("и ещё %d", len(names)-i))
			break
		}
		if m := seconds[name] / 60; m > 0 {
			parts = append(parts, fmt.Sprintf("%s %d мин", name, m))
			continue
		}
		parts = append(parts, name+" меньше минуты")
	}
	return strings.Join(parts, ", ")
}

var sessionOutcomes = map[string]string{
	"completed":   "засчитан",
	"interrupted": "прерван",
	"abandoned":   "брошен",
	"skipped":     "пропущен",
}

func sessionEntry(s JournalSession, now time.Time) models.JournalEntry {
	e := models.JournalEntry{Kind: JournalPomodoro, At: s.Start, End: s.End, Source: "помидор", Title: "Перерыв помидора"}
	focus := s.Kind == "focus"
	if focus {
		e.Title = "Помидор"
		if s.Title != "" {
			e.Title += " «" + s.Title + "»"
		}
	}
	var parts []string
	switch {
	case s.End != nil:
		if text := sessionOutcomes[s.Outcome]; text != "" {
			parts = append(parts, text)
		}
	case now.Sub(s.Start) < sessionOpenFor:
		e.Open = true
	default:
		parts = append(parts, "конец не записан")
	}
	if focus && s.WorkedSeconds != nil {
		parts = append(parts, fmt.Sprintf("работы %d мин из %d", *s.WorkedSeconds/60, s.PlannedSeconds/60))
	}
	e.Detail = strings.Join(parts, ", ")
	return e
}

func joinNonEmpty(sep string, values ...string) string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}

func ShortText(s string, limit int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= limit {
		return string(r)
	}
	kept := string(r[:limit-1])
	if r[limit-1] != ' ' {
		if at := strings.LastIndex(kept, " "); utf8.RuneCountInString(kept[:max(at, 0)])*3 >= limit*2 {
			kept = kept[:at]
		}
	}
	return strings.TrimRight(kept, " ,.;:—–-") + "…"
}

func MinutesWords(m int) string {
	switch {
	case m < 60:
		return fmt.Sprintf("%d мин", m)
	case m%60 == 0:
		return fmt.Sprintf("%d ч", m/60)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}

func JournalOf(entries []models.JournalEntry, kinds []string) []models.JournalEntry {
	if len(kinds) == 0 {
		return entries
	}
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	out := []models.JournalEntry{}
	for _, e := range entries {
		if want[e.Kind] {
			out = append(out, e)
		}
	}
	return out
}

func JournalLongerThan(entries []models.JournalEntry, least time.Duration) []models.JournalEntry {
	out := []models.JournalEntry{}
	for _, e := range entries {
		measured := e.Kind == JournalLaptop || e.Kind == JournalPhone || e.Kind == JournalMedia
		if measured && e.End != nil && e.End.Sub(e.At) < least {
			continue
		}
		out = append(out, e)
	}
	return out
}

var weekdayNames = [...]string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}

func JournalText(entries []models.JournalEntry, starts map[string]time.Time, loc *time.Location) string {
	var b strings.Builder
	date := ""
	for _, e := range entries {
		at := e.At.In(loc)
		if day := at.Format(dateLayout); day != date {
			date = day
			fmt.Fprintf(&b, "%s, %s\n", day, weekdayNames[at.Weekday()])
		}
		stillBefore := ""
		if start, known := starts[date]; known && e.Kind != JournalSleep && e.At.Before(start) {
			stillBefore = "(ещё день " + at.AddDate(0, 0, -1).Format("02.01") + ", до сна) "
		}
		b.WriteString("- " + stillBefore + JournalLine(e, loc) + "\n")
	}
	return b.String()
}

func JournalLine(e models.JournalEntry, loc *time.Location) string {
	at := e.At.In(loc)
	var b strings.Builder
	b.WriteString(at.Format("15:04"))
	switch {
	case e.Open:
		b.WriteString(", идёт сейчас,")
	case e.End != nil:
		end := e.End.In(loc)
		format := "15:04"
		if end.Format(dateLayout) != at.Format(dateLayout) {
			format = "02.01 15:04"
		}
		fmt.Fprintf(&b, "–%s (%s)", end.Format(format), MinutesWords(int(end.Sub(at)/time.Minute)))
	}
	b.WriteString(" " + e.Title)
	if e.Detail != "" {
		b.WriteString(" — " + e.Detail)
	}
	if e.Source != "" {
		b.WriteString(" [" + e.Source + "]")
	}
	return b.String()
}
