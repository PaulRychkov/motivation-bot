package logic

import (
	"slices"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	EventByPlan      = "plan"
	EventByConfirmed = PhaseSourceConfirmed
	EventByWorkout   = PhaseSourceWorkout
	EventByChain     = PhaseSourceChain
	EventByWordOnly  = PhaseSourceAssumed
	EventByEndOnly   = PhaseSourceEndOnly
	EventByDeclined  = "declined"
	EventByPending   = "pending"

	OutcomeHappened = "happened"
	OutcomeMissed   = "missed"
	OutcomeUnknown  = "unknown"

	missedInSleep    = "sleep"
	missedAtLaptop   = "laptop"
	missedNoWorkout  = "no_workout"
	missedByAnswer   = "answer"
	workoutSyncGrace = 2 * time.Hour
)

type EventLine struct {
	Title   string `json:"title"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Minutes int    `json:"minutes"`
	Source  string `json:"source"`
	Open    bool   `json:"open,omitempty"`
	Sport   bool   `json:"sport,omitempty"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

type eventEvidence struct {
	night        *HealthSession
	busy         []LaptopSpan
	bandCovers   bool
	bandReaches  bool
	trained      bool
	trainings    []LaptopSpan
	saidSkipped  bool
	sportSibling map[string]bool
}

func evidenceOf(in DayReportInput, loc *time.Location) eventEvidence {
	e := eventEvidence{
		night:       NightSleep(in.Health, in.Date, loc),
		bandCovers:  in.bandCoversDay(),
		bandReaches: in.bandReachesReport(),
		trained:     in.trained(loc),
		saidSkipped: in.toldSkipped(),
	}
	for _, s := range in.dayWorkouts(loc) {
		e.trainings = append(e.trainings, LaptopSpan{Start: s.Start, End: s.End})
	}
	for _, w := range in.Told {
		if start, end, ok := w.span(); ok && !w.Skipped {
			e.trainings = append(e.trainings, LaptopSpan{Start: start, End: end})
		}
	}
	if in.Laptop != nil {
		for _, s := range in.Laptop.Signs() {
			e.busy = append(e.busy, LaptopSpan{Start: s.From, End: s.To})
		}
	}
	return e
}

func (e eventEvidence) asleep(start, end time.Time) bool {
	return e.night != nil && mostly(overlap(start, end, e.night.Start, e.night.End), start, end)
}

func (e eventEvidence) trainedElsewhere(start, end time.Time) bool {
	return len(e.trainings) > 0 && !slices.ContainsFunc(e.trainings, func(s LaptopSpan) bool { return overlap(start, end, s.Start, s.End) > 0 })
}

func (e eventEvidence) sportJudge(start, end time.Time) (outcome, reason string) {
	switch {
	case e.saidSkipped:
		return OutcomeMissed, missedByAnswer
	case e.bandCovers && e.asleep(start, end):
		return OutcomeMissed, missedInSleep
	case e.bandCovers:
		return OutcomeMissed, missedNoWorkout
	case e.asleep(start, end):
		return OutcomeUnknown, missedInSleep
	case e.bandReaches && e.atLaptop(start, end):
		return OutcomeMissed, missedAtLaptop
	}
	return OutcomeUnknown, ""
}

func (e eventEvidence) judge(start, end time.Time) (outcome, reason string) {
	if e.asleep(start, end) {
		return OutcomeMissed, missedInSleep
	}
	if e.atLaptop(start, end) {
		return OutcomeMissed, missedAtLaptop
	}
	return OutcomeUnknown, ""
}

func (e eventEvidence) atLaptop(start, end time.Time) bool {
	spent := time.Duration(0)
	for _, s := range e.busy {
		spent += overlap(start, end, s.Start, s.End)
	}
	return mostly(spent, start, end)
}

func overlap(aFrom, aTo, bFrom, bTo time.Time) time.Duration {
	from, to := clampSpan(aFrom, aTo, bFrom, bTo)
	if !to.After(from) {
		return 0
	}
	return to.Sub(from)
}

func mostly(part time.Duration, start, end time.Time) bool {
	return end.After(start) && part*2 >= end.Sub(start)
}

func reportEvents(in DayReportInput, loc *time.Location) ([]plannedEvent, []EventLine) {
	evidence := evidenceOf(in, loc)
	completed := completedEvents(in.Tasks)
	var events []plannedEvent
	lines := []EventLine{}
	byWord := func(title string) {
		lines = append(lines, EventLine{Title: title, Source: EventByTold, Sport: true, Outcome: OutcomeHappened})
	}
	byPlan := func(ev plannedEvent, startMin string) {
		done := completed[eventKey(ev.Title, startMin)]
		if ev.Sport && evidence.trained && (!done || evidence.trainedElsewhere(ev.Start, ev.End)) {
			byWord(ev.Title)
			return
		}
		line := eventLine(ev, false, loc)
		if ev.Sport {
			line.Outcome, line.Reason = evidence.sportJudge(ev.Start, ev.End)
		} else {
			line.Outcome, line.Reason = evidence.judge(ev.Start, ev.End)
		}
		switch {
		case done && (ev.Sport || line.Reason != missedInSleep):
			line.Outcome, line.Reason = OutcomeHappened, ""
			events = append(events, ev)
		case evidence.trained && evidence.sportSibling[ev.Title] && line.Outcome == OutcomeMissed:
			line.Outcome, line.Reason = OutcomeUnknown, ""
		}
		lines = append(lines, line)
	}
	if in.Events == nil || len(in.Events.Events) == 0 {
		for _, ev := range plannedEvents(in.Tasks, in.Date, loc, in.To) {
			byPlan(ev, ev.Start.In(loc).Format("15:04"))
		}
		return events, lines
	}
	d := *in.Events
	evidence.sportSibling = sportSiblings(d.Events)
	realized, declined := d.realizedChains(), d.declinedChains()
	phases := map[string][]RealizedPhase{}
	for _, p := range d.Phases {
		phases[p.TaskID] = append(phases[p.TaskID], p)
	}
	for _, e := range d.Events {
		if e.RequiresPomodoro || e.DurationMin <= MomentMaxMin {
			continue
		}
		sport := SportEvent(e)
		start, end := d.plannedSpan(e)
		switch {
		case sport && evidence.trained && !realized[e.TaskID]:
			if start.Before(in.To) {
				byWord(e.Title)
			}
		case sport && evidence.saidSkipped:
			if start.Before(in.To) {
				lines = append(lines, EventLine{Title: e.Title, Source: EventByDeclined, Sport: true, Outcome: OutcomeMissed, Reason: missedByAnswer})
			}
		case declined[e.TaskID] && len(phases[e.TaskID]) == 0:
			if start.Before(in.To) {
				lines = append(lines, EventLine{Title: e.Title, Source: EventByDeclined, Sport: sport, Outcome: OutcomeMissed, Reason: missedByAnswer})
			}
		case realized[e.TaskID]:
			got := false
			for _, p := range phases[e.TaskID] {
				if !p.Start.Before(in.To) || (p.Source != EventByWorkout && evidence.asleep(p.Start, p.End)) {
					continue
				}
				ev := plannedEvent{Title: e.Title, Start: p.Start, End: p.End, Sport: sport, Source: p.Source}
				if ev.End.After(in.To) {
					ev.End = in.To
				}
				events = append(events, ev)
				line := eventLine(ev, p.Open, loc)
				line.Outcome = OutcomeHappened
				lines = append(lines, line)
				got = true
			}
			switch {
			case got || start.After(in.To):
			case sport && evidence.trained:
				byWord(e.Title)
			default:
				lines = append(lines, EventLine{Title: e.Title, Source: EventByPending, Sport: sport, Outcome: OutcomeUnknown})
			}
		default:
			if !start.Before(in.To) {
				continue
			}
			if end.After(in.To) {
				end = in.To
			}
			byPlan(plannedEvent{Title: e.Title, Start: start, End: end, Sport: sport, Source: EventByPlan}, clock(e.StartMin))
		}
	}
	return events, lines
}

func SportEvent(e PlanEvent) bool {
	return !e.RequiresPomodoro && (IsSportTitle(e.Title) || e.Measured())
}

func sportSiblings(events []PlanEvent) map[string]bool {
	out := map[string]bool{}
	for _, chain := range EventChains(events) {
		if !slices.ContainsFunc(chain, SportEvent) {
			continue
		}
		for _, e := range chain {
			if !SportEvent(e) {
				out[e.Title] = true
			}
		}
	}
	return out
}

func eventLine(ev plannedEvent, open bool, loc *time.Location) EventLine {
	start, end := ev.Start, ev.End
	if end.Before(start) {
		end = start
	}
	return EventLine{
		Title:   ev.Title,
		From:    start.In(loc).Format("15:04"),
		To:      end.In(loc).Format("15:04"),
		Minutes: int(end.Sub(start) / time.Minute),
		Source:  ev.Source,
		Open:    open,
		Sport:   ev.Sport,
	}
}

func eventKey(title, start string) string {
	return title + "|" + start
}

func completedEvents(tasks []models.DayTask) map[string]bool {
	out := map[string]bool{}
	for _, t := range tasks {
		if t.Kind == models.DayTaskEvent && t.Status == "completed" {
			out[eventKey(t.Title, t.Start)] = true
		}
	}
	return out
}
