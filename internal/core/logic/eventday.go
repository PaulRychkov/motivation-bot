package logic

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// EventDay is the plan of timed events for one local day together with what actually happened:
// realized phases (confirmed starts, band workouts) and the events the user said he has not started.
type EventDay struct {
	Day       time.Time
	Span      DaySpan
	Events    []PlanEvent
	Phases    []RealizedPhase
	Declined  map[string]bool
	Postponed map[string]bool
	CalledOff map[string]bool
	Workouts  []HealthSession

	Incomplete bool
}

func (d EventDay) declinedChains() map[string]bool {
	return fromFirstOf(d.Events, d.Declined)
}

func (d EventDay) notStartedChains() map[string]bool {
	out := fromFirstOf(d.Events, d.Declined)
	maps.Copy(out, fromFirstOf(d.Events, d.Postponed))
	return out
}

func fromFirstOf(events []PlanEvent, off map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, chain := range EventChains(events) {
		reached := false
		for _, e := range chain {
			reached = reached || off[e.TaskID]
			if reached {
				out[e.TaskID] = true
			}
		}
	}
	return out
}

func CalledOffChains(events []PlanEvent, off map[string]bool) map[string]bool {
	out := fromFirstOf(events, off)
	maps.Copy(out, off)
	for _, chain := range EventChains(events) {
		if slices.ContainsFunc(chain, func(e PlanEvent) bool { return off[e.TaskID] && SportEvent(e) }) {
			for _, e := range chain {
				out[e.TaskID] = true
			}
		}
	}
	return out
}

func (d EventDay) event(taskID string) (PlanEvent, bool) {
	for _, e := range d.Events {
		if e.TaskID == taskID {
			return e, true
		}
	}
	return PlanEvent{}, false
}

func (d EventDay) FindEvent(taskID, title string) (PlanEvent, bool) {
	if e, ok := d.event(taskID); ok && taskID != "" {
		return e, true
	}
	want := strings.ToLower(strings.TrimSpace(title))
	if want == "" {
		return PlanEvent{}, false
	}
	var exact, partial []PlanEvent
	for _, e := range d.Events {
		name := strings.ToLower(strings.TrimSpace(e.Title))
		switch {
		case name == want:
			exact = append(exact, e)
		case strings.Contains(name, want):
			partial = append(partial, e)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], true
	case len(exact) == 0 && len(partial) == 1:
		return partial[0], true
	}
	return PlanEvent{}, false
}

func (d EventDay) StartBefore(e PlanEvent, end time.Time) (start time.Time, measured bool) {
	for _, p := range d.Phases {
		if p.TaskID == e.TaskID && p.Start.Before(end) {
			return p.Start.UTC(), p.Source == PhaseSourceWorkout
		}
	}
	if e.DurationMin > 0 {
		return end.Add(-minutes(e.DurationMin)), false
	}
	return end.Add(-time.Minute), false
}

func (d EventDay) PlannedSpan(e PlanEvent) (time.Time, time.Time, bool) {
	if e.DurationMin <= 0 {
		return time.Time{}, time.Time{}, false
	}
	start := d.Day.Add(minutes(e.StartMin)).UTC()
	return start, start.Add(minutes(e.DurationMin)), true
}

func (d EventDay) offline(taskID string) bool {
	e, ok := d.event(taskID)
	return ok && !e.RequiresPomodoro
}

func (d EventDay) plannedSpan(e PlanEvent) (time.Time, time.Time) {
	start := d.Day.Add(minutes(e.StartMin))
	return start, start.Add(minutes(e.DurationMin))
}

// realizedChains returns the task ids of events whose chain already has a realized phase:
// for them the plan no longer says when they happen, the facts do.
func (d EventDay) realizedChains() map[string]bool {
	phased := map[string]bool{}
	for _, p := range d.Phases {
		phased[p.TaskID] = true
	}
	out := map[string]bool{}
	for _, chain := range EventChains(d.Events) {
		realized := false
		for _, e := range chain {
			if phased[e.TaskID] {
				realized = true
				break
			}
		}
		if !realized {
			continue
		}
		for _, e := range chain {
			out[e.TaskID] = true
		}
	}
	return out
}

// ChainRealized reports whether the event or an event of its chain has already started in fact.
func (d EventDay) ChainRealized(taskID string) bool {
	return d.realizedChains()[taskID]
}

// Busy reports the offline event the user is in now. Started chains count by their realized times
// (a late start moves the whole chain), the rest by the plan; an event the user said he has not
// started does not keep him busy.
func (d EventDay) Busy(now time.Time) (string, bool) {
	for _, p := range d.Phases {
		if !d.offline(p.TaskID) {
			continue
		}
		if !p.Start.After(now) && (p.Open || now.Before(p.End)) {
			return p.Title, true
		}
	}
	realized, declined := d.realizedChains(), d.notStartedChains()
	for _, e := range d.Events {
		if e.RequiresPomodoro || e.Missed || realized[e.TaskID] || declined[e.TaskID] || e.DurationMin <= 0 {
			continue
		}
		start, end := d.plannedSpan(e)
		if !start.After(now) && now.Before(end) {
			return e.Title, true
		}
	}
	return "", false
}

// LastOfflineEnd is the latest moment before now when an offline event ended, by facts for started
// chains and by plan for the others.
func (d EventDay) LastOfflineEnd(now time.Time) (time.Time, bool) {
	var latest time.Time
	found := false
	take := func(t time.Time) {
		if t.After(now) {
			return
		}
		if !found || t.After(latest) {
			latest, found = t, true
		}
	}
	for _, p := range d.Phases {
		if p.Open || !d.offline(p.TaskID) {
			continue
		}
		take(p.End)
	}
	realized, declined := d.realizedChains(), d.notStartedChains()
	for _, e := range d.Events {
		if e.RequiresPomodoro || e.Missed || realized[e.TaskID] || declined[e.TaskID] || e.DurationMin <= 0 {
			continue
		}
		_, end := d.plannedSpan(e)
		take(end)
	}
	return latest, found
}

// LastUseful is when useful activity outside pomodoros (the gym, a confirmed useful event) last
// went on: the end of the latest useful realized phase, or now while one is still running.
func (d EventDay) LastUseful(now time.Time) (time.Time, bool) {
	var latest time.Time
	found := false
	for _, p := range d.Phases {
		if p.ActivityKind != ActivityUseful || p.Start.After(now) {
			continue
		}
		end := p.End
		if p.Open || end.After(now) {
			end = now
		}
		if !found || end.After(latest) {
			latest, found = end, true
		}
	}
	return latest, found
}

// Contradiction finds a realized non-rest phase that shows the user was busy in [from, to], the
// window a nudge claimed he was idle. A short window counts when the phase covers its end; a long
// one needs at least ten minutes (or half the window) of overlap.
func (d EventDay) Contradiction(from, to, now time.Time) (RealizedPhase, bool) {
	need := 10 * time.Minute
	if half := to.Sub(from) / 2; half < need {
		need = half
	}
	for _, p := range d.Phases {
		if p.ActivityKind == ActivityRest {
			continue
		}
		end := p.End
		if p.Open {
			end = now
		}
		if p.Start.After(to) || !end.After(from) {
			continue
		}
		if !p.Start.After(to) && end.After(to) {
			return p, true
		}
		lo, hi := p.Start, end
		if lo.Before(from) {
			lo = from
		}
		if hi.After(to) {
			hi = to
		}
		if need > 0 && hi.Sub(lo) >= need {
			return p, true
		}
	}
	return RealizedPhase{}, false
}

var yesWords = []string{"да", "ага", "угу", "начал", "начала", "начали", "иду", "собираюсь", "уже", "yes", "yep", "ok", "ок", "конечно", "+"}
var noWords = []string{"нет", "неа", "не", "ещё", "еще", "no", "пока", "позже", "-"}

// ParseYesNo reads a short reply to a yes/no question. Long free text is left to the dialog agent.
func ParseYesNo(text string) (string, bool) {
	words := strings.FieldsFunc(strings.ToLower(strings.TrimSpace(text)), func(r rune) bool {
		return unicode.IsSpace(r) || (unicode.IsPunct(r) && r != '+' && r != '-')
	})
	if len(words) == 0 || len(words) > 4 {
		return "", false
	}
	first := words[0]
	for _, w := range noWords {
		if first == w {
			return "no", true
		}
	}
	for _, w := range yesWords {
		if first == w {
			return "yes", true
		}
	}
	return "", false
}

var refusalPhrases = [][]string{
	{"не", "пойду"}, {"не", "иду"}, {"не", "поеду"}, {"не", "буду"}, {"не", "получится"}, {"не", "смогу"}, {"не", "сегодня"},
	{"пропущу"}, {"пропускаю"}, {"пропускаем"}, {"пропустил"}, {"пропустила"}, {"пропустить"},
	{"отмена"}, {"отменяю"}, {"отменяем"}, {"отменил"}, {"отменила"}, {"отменить"}, {"отмени"},
}

var refusalFillers = map[string]bool{
	"я": true, "сегодня": true, "в": true, "во": true, "на": true, "зал": true, "тренировку": true, "тренировка": true,
	"тренировки": true, "туда": true, "это": true, "уже": true, "все": true, "нет": true, "неа": true, "наверное": true,
	"наверно": true, "точно": true, "увы": true, "сборы": true,
}

const refusalMaxWords = 6

func ParseRefusal(text string) bool {
	words := strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	})
	if len(words) == 0 || len(words) > refusalMaxWords {
		return false
	}
	refused := false
	for i := 0; i < len(words); {
		if n := refusalAt(words[i:]); n > 0 {
			refused, i = true, i+n
			continue
		}
		if !refusalFillers[words[i]] {
			return false
		}
		i++
	}
	return refused
}

func refusalAt(words []string) int {
	for _, phrase := range refusalPhrases {
		if len(words) >= len(phrase) && slices.Equal(words[:len(phrase)], phrase) {
			return len(phrase)
		}
	}
	return 0
}

const questionCallbackPrefix = "q:"

// QuestionCallback is the inline button payload of an answer to a bot question (fits Telegram's 64 bytes).
func QuestionCallback(questionID, answer string) string {
	return questionCallbackPrefix + questionID + ":" + answer
}

// ParseQuestionCallback reads a payload made by QuestionCallback.
func ParseQuestionCallback(data string) (string, string, bool) {
	rest, ok := strings.CutPrefix(data, questionCallbackPrefix)
	if !ok {
		return "", "", false
	}
	id, answer, ok := strings.Cut(rest, ":")
	if !ok || id == "" || (answer != "yes" && answer != "no") {
		return "", "", false
	}
	return id, answer, true
}
