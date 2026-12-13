package logic

import (
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

// Where the time of an offline event in the day report comes from.
const (
	EventByPlan      = "plan"
	EventByConfirmed = PhaseSourceConfirmed
	EventByWorkout   = PhaseSourceWorkout
	EventByChain     = PhaseSourceChain
	EventByDeclined  = "declined"
	EventByPending   = "pending"
)

// EventLine is one offline event of the day as the report places it.
type EventLine struct {
	Title   string `json:"title"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Minutes int    `json:"minutes"`
	Source  string `json:"source"`
	Open    bool   `json:"open,omitempty"`
}

// reportEvents places the day's offline events (timed, without pomodoros). With the realized event
// day a started chain is placed by its realized phases (a late start moves the whole chain, the gym
// takes the band workout), an event the user said he has not started is left out, and the rest
// stay on the plan. Without it the plan of the day snapshot is used as before.
func reportEvents(in DayReportInput, loc *time.Location) ([]plannedEvent, []EventLine) {
	if in.Events == nil || len(in.Events.Events) == 0 {
		events := plannedEvents(in.Tasks, in.Date, loc, in.To)
		lines := make([]EventLine, 0, len(events))
		for _, ev := range events {
			lines = append(lines, eventLine(ev, false, loc))
		}
		return events, lines
	}
	d := *in.Events
	realized, declined := d.realizedChains(), d.declinedChains()
	phases := map[string][]RealizedPhase{}
	for _, p := range d.Phases {
		phases[p.TaskID] = append(phases[p.TaskID], p)
	}
	completed := completedEvents(in.Tasks)
	var events []plannedEvent
	lines := []EventLine{}
	for _, e := range d.Events {
		if e.RequiresPomodoro || e.DurationMin <= 0 {
			continue
		}
		sport := IsSportTitle(e.Title) || e.Measured()
		switch {
		case e.Missed && !realized[e.TaskID]:
		case declined[e.TaskID] && len(phases[e.TaskID]) == 0:
			if start, _ := d.plannedSpan(e); start.Before(in.To) {
				lines = append(lines, EventLine{Title: e.Title, Source: EventByDeclined})
			}
		case realized[e.TaskID]:
			got := false
			for _, p := range phases[e.TaskID] {
				if !p.Start.Before(in.To) {
					continue
				}
				ev := plannedEvent{Title: e.Title, Start: p.Start, End: p.End, Sport: sport, Source: p.Source, Done: true}
				if ev.End.After(in.To) {
					ev.End = in.To
				}
				events = append(events, ev)
				lines = append(lines, eventLine(ev, p.Open, loc))
				got = true
			}
			if !got && !d.Day.Add(minutes(e.StartMin)).After(in.To) {
				lines = append(lines, EventLine{Title: e.Title, Source: EventByPending})
			}
		default:
			start, end := d.plannedSpan(e)
			if !start.Before(in.To) {
				continue
			}
			if end.After(in.To) {
				end = in.To
			}
			ev := plannedEvent{Title: e.Title, Start: start, End: end, Sport: sport, Source: EventByPlan, Done: completed[eventKey(e.Title, clock(e.StartMin))]}
			events = append(events, ev)
			lines = append(lines, eventLine(ev, false, loc))
		}
	}
	return events, lines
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
	}
}

func eventKey(title, start string) string {
	return title + "|" + start
}

// completedEvents is the timed events of the day snapshot that were marked completed, by title and
// planned start: such an event happened even when no start was confirmed in the dialog.
func completedEvents(tasks []models.DayTask) map[string]bool {
	out := map[string]bool{}
	for _, t := range tasks {
		if t.Kind == models.DayTaskEvent && t.Status == "completed" {
			out[eventKey(t.Title, t.Start)] = true
		}
	}
	return out
}
