package logic

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

const planSlack = 10 * time.Minute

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
	Wake       DayWake
	BandUntil  *time.Time
	AsOf       time.Time
}

const (
	bandBehind    = time.Hour
	sportUnproven = "; была ли тренировка в другое время — неизвестно: с браслета они известны только по %s, поэтому «не было» не говори"
)

func (d EventDay) unproven(chain []PlanEvent, loc *time.Location) string {
	if d.BandUntil == nil || len(d.Workouts) > 0 || d.AsOf.Sub(*d.BandUntil) < bandBehind {
		return ""
	}
	if !slices.ContainsFunc(chain, SportEvent) {
		return ""
	}
	return fmt.Sprintf(sportUnproven, clockText(*d.BandUntil, d.AsOf, loc))
}

const (
	sleptUntil = "Он спал до %s, поэтому в это время их не было и не будет"
	upSince    = "Телефон и ноутбук он впервые за день взял в %s, похоже, до этого спал, и в своё время их не было"
	sleptOver  = "Проспано начало: %s. %s; вместе они занимают %s, новое время он ещё не называл"
)

func (d EventDay) wokeUp(night *HealthSession) (at time.Time, words string) {
	switch {
	case night != nil && !night.Cut && !night.MaybeUnfinished():
		return night.End, sleptUntil
	case d.Wake.Source == WakeByActivity:
		return d.Wake.At, upSince
	case night != nil:
		return night.End, sleptUntil
	}
	return time.Time{}, ""
}

func (d EventDay) declinedChains() map[string]bool {
	return fromFirstOf(d.Events, d.Declined)
}

func (d EventDay) notStartedChains() map[string]bool {
	out := fromFirstOf(d.Events, d.Declined)
	maps.Copy(out, fromFirstOf(d.Events, d.Postponed))
	return out
}

func (d EventDay) overslept(night *HealthSession, loc *time.Location) []string {
	woke, words := d.wokeUp(night)
	if woke.IsZero() {
		return nil
	}
	settled := d.notStartedChains()
	maps.Copy(settled, d.CalledOff)
	for _, p := range d.Phases {
		settled[p.TaskID] = true
	}
	var out []string
	for _, chain := range EventChains(d.Events) {
		first, last := chain[0], chain[len(chain)-1]
		if !d.Day.Add(time.Duration(first.StartMin) * time.Minute).Before(woke) {
			continue
		}
		if slices.ContainsFunc(chain, func(e PlanEvent) bool {
			return e.RequiresPomodoro || settled[e.TaskID] || SportEvent(e) && len(d.Workouts) > 0
		}) {
			continue
		}
		var names []string
		for _, e := range chain {
			names = append(names, fmt.Sprintf("%s %s–%s", e.Title, minuteText(e.StartMin), minuteText(e.EndMin())))
		}
		out = append(out, fmt.Sprintf(sleptOver, strings.Join(names, ", "), fmt.Sprintf(words, woke.In(loc).Format("15:04")), DurationText(last.EndMin()-first.StartMin))+d.unproven(chain, loc))
	}
	return out
}

func minuteText(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/60%24, minute%60)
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
		if p.TaskID == e.TaskID && p.Start.Before(end) && p.Source != PhaseSourceAssumed {
			return p.Start.UTC(), p.Source == PhaseSourceWorkout
		}
	}
	start = end.Add(-minutes(max(e.DurationMin, 1)))
	for _, p := range d.earlierInChain(e) {
		if !p.Open && p.End.After(start) && p.End.Before(end) {
			start = p.End.UTC()
		}
	}
	return start, false
}

func (d EventDay) earlierInChain(e PlanEvent) []RealizedPhase {
	var out []RealizedPhase
	for _, chain := range EventChains(d.Events) {
		at := slices.IndexFunc(chain, func(other PlanEvent) bool { return other.TaskID == e.TaskID })
		for _, before := range chain[:max(at, 0)] {
			for _, p := range d.Phases {
				if p.TaskID == before.TaskID {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func (d EventDay) LikelySpan(e PlanEvent, now time.Time) (RealizedPhase, bool) {
	for _, p := range d.Phases {
		if p.TaskID == e.TaskID && !p.Open && !p.End.After(now) {
			return p, true
		}
	}
	start, end := d.plannedSpan(e)
	outrun := slices.ContainsFunc(d.earlierInChain(e), func(p RealizedPhase) bool {
		return p.Open || p.End.After(start.Add(planSlack))
	})
	return RealizedPhase{TaskID: e.TaskID, Title: e.Title, Start: start, End: end, Source: PhaseSourceAssumed}, e.DurationMin > 0 && !end.After(now) && !outrun
}

func (d EventDay) offline(taskID string) bool {
	e, ok := d.event(taskID)
	return ok && !e.RequiresPomodoro
}

func (d EventDay) plannedSpan(e PlanEvent) (time.Time, time.Time) {
	start := d.Day.Add(minutes(e.StartMin))
	return start, start.Add(minutes(e.DurationMin))
}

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

func (d EventDay) ChainRealized(taskID string) bool {
	return d.realizedChains()[taskID]
}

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

func QuestionCallback(questionID, answer string) string {
	return questionCallbackPrefix + questionID + ":" + answer
}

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
