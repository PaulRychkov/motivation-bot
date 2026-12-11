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
)

type PlanEvent struct {
	TaskID       string
	Title        string
	StartMin     int
	DurationMin  int
	ActivityKind string
	ConfirmStart bool
	MeasuredBy   string
	// RequiresPomodoro marks work blocks; events without pomodoros (gym, road, lunch) are offline time.
	RequiresPomodoro bool
}

func (e PlanEvent) EndMin() int { return e.StartMin + e.DurationMin }

func (e PlanEvent) Measured() bool { return e.MeasuredBy == MeasuredByWorkout }

type EventFact struct {
	TaskID string
	Start  time.Time
	End    *time.Time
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
	Day      time.Time
	Events   []PlanEvent
	Facts    []EventFact
	Workouts []HealthSession
	Now      time.Time
	Grace    time.Duration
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

func realizeChain(in RealizeInput, chain []PlanEvent, facts map[string]EventFact, used map[string]bool) []RealizedPhase {
	measured := -1
	for i, e := range chain {
		if e.Measured() {
			measured = i
			break
		}
	}
	anchor := -1
	for i, e := range chain {
		if _, ok := facts[e.TaskID]; ok {
			anchor = i
			break
		}
	}
	var workout *HealthSession
	if measured >= 0 {
		workout = matchWorkout(in, chain, measured, facts, anchor, used)
	}
	if anchor < 0 && workout == nil {
		return nil
	}
	starts := make([]time.Time, len(chain))
	ends := make([]time.Time, len(chain))
	sources := make([]string, len(chain))
	if workout != nil {
		starts[measured], ends[measured], sources[measured] = workout.Start, workout.End, PhaseSourceWorkout
		for i := measured - 1; i >= 0; i-- {
			ends[i] = starts[i+1]
			starts[i] = ends[i].Add(-minutes(chain[i].DurationMin))
			sources[i] = PhaseSourceChain
		}
		for i := measured + 1; i < len(chain); i++ {
			starts[i] = ends[i-1]
			ends[i] = starts[i].Add(minutes(chain[i].DurationMin))
			sources[i] = PhaseSourceChain
		}
		if anchor >= 0 && anchor < measured {
			f := facts[chain[anchor].TaskID]
			starts[anchor], sources[anchor] = f.Start, PhaseSourceConfirmed
			for i := 0; i < anchor; i++ {
				sources[i] = ""
			}
		}
	} else {
		f := facts[chain[anchor].TaskID]
		starts[anchor], sources[anchor] = f.Start, PhaseSourceConfirmed
		ends[anchor] = f.Start.Add(minutes(chain[anchor].DurationMin))
		for i := anchor + 1; i < len(chain); i++ {
			starts[i] = ends[i-1]
			ends[i] = starts[i].Add(minutes(chain[i].DurationMin))
			sources[i] = PhaseSourceChain
		}
	}
	for i, e := range chain {
		if sources[i] == "" {
			continue
		}
		if f, ok := facts[e.TaskID]; ok && f.End != nil && f.End.After(starts[i]) {
			ends[i] = *f.End
			for j := i + 1; j < len(chain) && sources[j] == PhaseSourceChain; j++ {
				starts[j] = ends[j-1]
				ends[j] = starts[j].Add(minutes(chain[j].DurationMin))
			}
		}
	}
	var out []RealizedPhase
	waitingForWorkout := measured >= 0 && workout == nil && !factEnded(facts, chain[measured].TaskID)
	for i, e := range chain {
		if sources[i] == "" {
			continue
		}
		if waitingForWorkout && i > measured {
			break
		}
		p := RealizedPhase{
			TaskID:       e.TaskID,
			Title:        e.Title,
			ActivityKind: EffectiveActivityKind(e.ActivityKind),
			Start:        starts[i],
			End:          ends[i],
			Source:       sources[i],
		}
		if !p.Start.Before(in.Now) {
			break
		}
		if waitingForWorkout && i == measured {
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

func matchWorkout(in RealizeInput, chain []PlanEvent, measured int, facts map[string]EventFact, anchor int, used map[string]bool) *HealthSession {
	dayEnd := in.Day.Add(24 * time.Hour)
	earliest := in.Day
	if anchor >= 0 && anchor <= measured {
		earliest = facts[chain[anchor].TaskID].Start
	}
	planned := in.Day.Add(minutes(chain[measured].StartMin))
	if anchor >= 0 && anchor <= measured {
		planned = earliest
		for i := anchor; i < measured; i++ {
			planned = planned.Add(minutes(chain[i].DurationMin))
		}
	}
	var best *HealthSession
	var bestGap time.Duration
	for i := range in.Workouts {
		w := in.Workouts[i]
		if w.Kind != PhoneWorkout || used[w.RecordID] || !w.End.After(w.Start) {
			continue
		}
		if w.Start.Before(earliest) || !w.Start.Before(dayEnd) || w.Start.Before(in.Day) {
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

func factEnded(facts map[string]EventFact, taskID string) bool {
	f, ok := facts[taskID]
	return ok && f.End != nil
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
