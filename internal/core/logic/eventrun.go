package logic

import (
	"sort"
	"time"
)

const (
	ActivityUseful    = "useful"
	ActivityUnplanned = "unplanned"
	ActivityRest      = "rest"

	MeasuredByWorkout = "workout"

	PhaseSourceConfirmed = "confirmed"
	PhaseSourceWorkout   = "workout"
	PhaseSourceChain     = "chain"
	PhaseSourceAssumed   = "assumed"
	PhaseSourceEndOnly   = "end_only"

	workoutStartSlack = 30 * time.Minute
	occurrenceMissed  = "missed"
	occurrencePending = "pending"
)

type PlanEvent struct {
	TaskID       string
	Title        string
	StartMin     int
	DurationMin  int
	ActivityKind string
	ConfirmStart bool
	MeasuredBy   string
	Missed       bool
	// RequiresPomodoro marks work blocks; events without pomodoros (gym, road, lunch) are offline time.
	RequiresPomodoro bool
}

func (e PlanEvent) EndMin() int { return e.StartMin + e.DurationMin }

func (e PlanEvent) Measured() bool { return e.MeasuredBy == MeasuredByWorkout }

type EventFact struct {
	TaskID      string
	Start       time.Time
	End         *time.Time
	StartByPlan bool
	EndByPlan   bool
}

func (f EventFact) source() string {
	switch {
	case f.StartByPlan && f.EndByPlan:
		return PhaseSourceAssumed
	case f.StartByPlan:
		return PhaseSourceEndOnly
	}
	return PhaseSourceConfirmed
}

type RealizedPhase struct {
	TaskID       string
	Title        string
	ActivityKind string
	Start        time.Time
	End          time.Time
	Open         bool
	Source       string
}

type RealizeInput struct {
	Day       time.Time
	Span      DaySpan
	Events    []PlanEvent
	Facts     []EventFact
	Cancelled map[string]bool
	Workouts  []HealthSession
	Now       time.Time
	Grace     time.Duration
}

func EffectiveActivityKind(kind string) string {
	switch kind {
	case ActivityUnplanned, ActivityRest:
		return kind
	default:
		return ActivityUseful
	}
}

func PlanEventsFrom(byID map[string]map[string]any, occs []map[string]any, open func(map[string]any) bool) []PlanEvent {
	seen := map[string]bool{}
	var out []PlanEvent
	for _, occ := range occs {
		taskID, _ := occ["task_id"].(string)
		task, ok := byID[taskID]
		if !ok || seen[taskID] || (open != nil && !open(task)) {
			continue
		}
		start, ok := task["start_time_minutes"].(float64)
		if !ok {
			continue
		}
		seen[taskID] = true
		dur, _ := task["estimated_duration_minutes"].(float64)
		title, _ := task["title"].(string)
		kind, _ := task["activity_kind"].(string)
		confirm, _ := task["confirm_start"].(bool)
		measured, _ := task["measured_by"].(string)
		status, _ := occ["status"].(string)
		requires := true
		if v, ok := task["requires_pomodoro"].(bool); ok {
			requires = v
		}
		out = append(out, PlanEvent{
			TaskID:       taskID,
			Title:        title,
			StartMin:     int(start),
			DurationMin:  int(dur),
			ActivityKind: EffectiveActivityKind(kind),
			ConfirmStart: confirm,
			MeasuredBy:   measured,
			Missed:       status == occurrenceMissed,

			RequiresPomodoro: requires,
		})
	}
	sortPlanEvents(out)
	return out
}

func sortPlanEvents(events []PlanEvent) {
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].StartMin != events[j].StartMin {
			return events[i].StartMin < events[j].StartMin
		}
		return events[i].TaskID < events[j].TaskID
	})
}

func EventChains(events []PlanEvent) [][]PlanEvent {
	sorted := append([]PlanEvent(nil), events...)
	sortPlanEvents(sorted)
	var chains [][]PlanEvent
	for _, e := range sorted {
		if e.DurationMin <= 0 {
			continue
		}
		n := len(chains)
		if n > 0 {
			last := chains[n-1][len(chains[n-1])-1]
			if e.StartMin == last.EndMin() {
				chains[n-1] = append(chains[n-1], e)
				continue
			}
		}
		chains = append(chains, []PlanEvent{e})
	}
	return chains
}

func RealizeEvents(in RealizeInput) []RealizedPhase {
	facts := map[string]EventFact{}
	for _, f := range in.Facts {
		if prev, ok := facts[f.TaskID]; !ok || f.Start.After(prev.Start) {
			facts[f.TaskID] = f
		}
	}
	used := map[string]bool{}
	var out []RealizedPhase
	for _, chain := range EventChains(in.Events) {
		out = append(out, realizeChain(in, chain, facts, used)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

type phaseSpan struct {
	start, end           time.Time
	startKnown, endKnown bool
	source               string
}

func realizeChain(in RealizeInput, chain []PlanEvent, facts map[string]EventFact, used map[string]bool) []RealizedPhase {
	for i, e := range chain {
		if in.Cancelled[e.TaskID] {
			out := realizeChain(in, chain[:i], facts, used)
			return append(out, realizeChain(in, chain[i+1:], facts, used)...)
		}
	}
	if len(chain) == 0 {
		return nil
	}
	measured := -1
	for i, e := range chain {
		if e.Measured() {
			measured = i
			break
		}
	}
	spans := make([]phaseSpan, len(chain))
	for i, e := range chain {
		f, ok := facts[e.TaskID]
		if !ok {
			continue
		}
		spans[i] = phaseSpan{start: f.Start, startKnown: true, source: f.source()}
		if f.End != nil && f.End.After(f.Start) {
			spans[i].end, spans[i].endKnown = *f.End, true
		}
	}
	if measured >= 0 {
		if w := matchWorkout(in, chain, measured, facts, used); w != nil {
			spans[measured] = phaseSpan{start: w.Start, end: w.End, startKnown: true, endKnown: true, source: PhaseSourceWorkout}
		}
	}
	first := -1
	for i := range spans {
		if spans[i].startKnown {
			first = i
			break
		}
	}
	if first < 0 {
		return nil
	}
	if spans[first].source == PhaseSourceWorkout {
		for i := first - 1; i >= 0; i-- {
			spans[i].end = spans[i+1].start
			spans[i].start = spans[i].end.Add(-minutes(chain[i].DurationMin))
			spans[i].source = PhaseSourceChain
		}
	}
	for i := first; i < len(chain); i++ {
		if !spans[i].startKnown {
			spans[i].start, spans[i].source = spans[i-1].end, PhaseSourceChain
		}
		if spans[i].endKnown {
			continue
		}
		spans[i].end = spans[i].start.Add(minutes(chain[i].DurationMin))
		if next := nextKnown(spans, i); next > i {
			limit := spans[next].start
			for k := i + 1; k < next; k++ {
				limit = limit.Add(-minutes(chain[k].DurationMin))
			}
			if !limit.After(spans[i].start) {
				limit = earlier(spans[i].end, spans[next].start)
			}
			spans[i].end = limit
		}
	}
	waiting := measured >= first && !spans[measured].endKnown && nextKnown(spans, measured) < 0
	var out []RealizedPhase
	for i, e := range chain {
		sp := spans[i]
		if sp.source == "" {
			continue
		}
		if waiting && i > measured {
			break
		}
		if !sp.start.Before(in.Now) {
			break
		}
		if !sp.end.After(sp.start) {
			continue
		}
		p := RealizedPhase{
			TaskID:       e.TaskID,
			Title:        e.Title,
			ActivityKind: EffectiveActivityKind(e.ActivityKind),
			Start:        sp.start,
			End:          sp.end,
			Source:       sp.source,
		}
		if waiting && i == measured {
			if limit := p.End.Add(in.Grace); in.Now.Before(limit) {
				p.End, p.Open = in.Now, true
			}
		} else if p.End.After(in.Now) {
			p.End, p.Open = in.Now, true
		}
		out = append(out, p)
	}
	return out
}

func nextKnown(spans []phaseSpan, i int) int {
	for k := i + 1; k < len(spans); k++ {
		if spans[k].startKnown && spans[k].start.After(spans[i].start) {
			return k
		}
	}
	return -1
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func matchWorkout(in RealizeInput, chain []PlanEvent, measured int, facts map[string]EventFact, used map[string]bool) *HealthSession {
	span := in.Span
	if span.From.IsZero() {
		span = DaySpan{From: in.Day, To: in.Day.Add(24 * time.Hour)}
	}
	earliest, latest := span.From, span.To
	planned := in.Day.Add(minutes(chain[measured].StartMin))
	for i := measured; i >= 0; i-- {
		f, ok := facts[chain[i].TaskID]
		if !ok {
			continue
		}
		planned = f.Start
		for k := i; k < measured; k++ {
			planned = planned.Add(minutes(chain[k].DurationMin))
		}
		earliest = f.Start
		if i == measured {
			earliest = f.Start.Add(-workoutStartSlack)
		}
		latest = planned.Add(minutes(chain[measured].DurationMin) + in.Grace)
		if i == measured && f.End != nil {
			latest = *f.End
		}
		break
	}
	var best *HealthSession
	var bestGap time.Duration
	for i := range in.Workouts {
		w := in.Workouts[i]
		if w.Kind != PhoneWorkout || used[w.RecordID] || !w.End.After(w.Start) {
			continue
		}
		if !span.Has(w.Start) || w.Start.Before(earliest) || w.Start.After(latest) {
			continue
		}
		gap := w.Start.Sub(planned)
		if gap < 0 {
			gap = -gap
		}
		if best == nil || gap < bestGap {
			best, bestGap = &in.Workouts[i], gap
		}
	}
	if best != nil {
		used[best.RecordID] = true
	}
	return best
}

func minutes(n int) time.Duration { return time.Duration(n) * time.Minute }

func BusyPhase(phases []RealizedPhase, now time.Time) (RealizedPhase, bool) {
	for _, p := range phases {
		if p.ActivityKind == ActivityRest {
			continue
		}
		if !p.Start.After(now) && (p.Open || now.Before(p.End)) {
			return p, true
		}
	}
	return RealizedPhase{}, false
}

func LatestRealizedEnd(phases []RealizedPhase, now time.Time) (time.Time, bool) {
	var latest time.Time
	found := false
	for _, p := range phases {
		end := p.End
		if p.Open {
			end = now
		}
		if end.After(now) {
			end = now
		}
		if !found || end.After(latest) {
			latest, found = end, true
		}
	}
	return latest, found
}
