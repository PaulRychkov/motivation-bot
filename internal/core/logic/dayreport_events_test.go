package logic

import (
	"strings"
	"testing"
	"time"
)

func reportGymDay() []PlanEvent {
	events := gymDay()
	for i := range events {
		if events[i].TaskID == "work" {
			events[i].RequiresPomodoro = true
		}
	}
	return events
}

func eventReportInput(day EventDay, health []HealthSession) DayReportInput {
	return DayReportInput{
		Date:          "2026-12-11",
		Location:      eventLoc,
		From:          evAt(6, 0),
		To:            evAt(22, 0),
		TargetMinutes: 360,
		TasksOK:       true,
		SessionsOK:    true,
		HealthOK:      true,
		Health:        health,
		Events:        &day,
	}
}

func realizedDay(facts []EventFact, workouts []HealthSession, declined map[string]bool) EventDay {
	events := reportGymDay()
	day := evAt(0, 0)
	return EventDay{
		Day:      day,
		Events:   events,
		Declined: declined,
		Phases: RealizeEvents(RealizeInput{
			Day: day, Events: events, Facts: facts, Workouts: workouts, Now: evAt(22, 0), Grace: 30 * time.Minute,
		}),
	}
}

func eventLineByTitle(t *testing.T, lines []EventLine, title string) EventLine {
	t.Helper()
	for _, l := range lines {
		if l.Title == title {
			return l
		}
	}
	t.Fatalf("no event line %q in %+v", title, lines)
	return EventLine{}
}

func hourMinutes(r DayReport, from string, class DayClass) int {
	for _, h := range r.Hours {
		if h.From != from {
			continue
		}
		for _, p := range h.Parts {
			if p.Class == class {
				return p.Minutes
			}
		}
	}
	return 0
}

func TestDayReportPlacesEventsByRealizedTimes(t *testing.T) {
	gym := workout(evAt(7, 35), evAt(8, 45))
	day := realizedDay([]EventFact{{TaskID: "prep", Start: evAt(7, 0)}}, []HealthSession{gym}, nil)
	r := BuildDayReport(eventReportInput(day, []HealthSession{gym}))

	prep := eventLineByTitle(t, r.Events, "Сборы в зал")
	if prep.From != "07:00" || prep.To != "07:35" || prep.Source != EventByConfirmed {
		t.Fatalf("preparation from the confirmed start to the band workout: %+v", prep)
	}
	g := eventLineByTitle(t, r.Events, "Зал")
	if g.From != "07:35" || g.To != "08:45" || g.Source != EventByWorkout {
		t.Fatalf("gym by the band: %+v", g)
	}
	road := eventLineByTitle(t, r.Events, "Дорога из зала")
	if road.From != "08:45" || road.To != "09:15" || road.Source != EventByChain {
		t.Fatalf("road follows the gym: %+v", road)
	}
	lunch := eventLineByTitle(t, r.Events, "Обед")
	if lunch.From != "14:00" || lunch.To != "15:00" || lunch.Source != EventByPlan {
		t.Fatalf("a chain nobody started stays on the plan: %+v", lunch)
	}
	for _, l := range r.Events {
		if l.Title == "Работа" {
			t.Fatalf("a work window with pomodoros is not an offline event: %+v", l)
		}
	}

	if r.SportMinutes != 70 {
		t.Fatalf("sport is the band workout, got %d", r.SportMinutes)
	}
	if r.NeutralMinutes != 35+30+60 {
		t.Fatalf("neutral: preparation 35 + road 30 + lunch 60, got %d", r.NeutralMinutes)
	}
	if n := hourMinutes(r, "06:00", ClassNeutral); n != 0 {
		t.Fatalf("the planned 06:40 preparation did not happen then: %d neutral minutes at 06:00", n)
	}
	if n := hourMinutes(r, "09:00", ClassNeutral); n != 15 {
		t.Fatalf("the road runs till 09:15 by fact: %d neutral minutes at 09:00", n)
	}

	facts := RenderDayReport(r).Facts
	if !strings.Contains(facts, "События по факту: 07:00–07:35 Сборы в зал (старт подтверждён); 07:35–08:45 Зал (по браслету); 08:45–09:15 Дорога из зала (сдвинуто за фактом); 14:00–15:00 Обед (по плану).") {
		t.Fatalf("events line in facts:\n%s", facts)
	}
	found := false
	for _, a := range r.Activities {
		if a.Name == "Дорога из зала" {
			found = a.Source == sourceFact && a.Minutes == 30
		}
	}
	if !found {
		t.Fatalf("the road is an activity placed by fact: %+v", r.Activities)
	}
}

func TestDayReportLeavesOutDeclinedEvents(t *testing.T) {
	day := realizedDay(nil, nil, map[string]bool{"lunch": true})
	r := BuildDayReport(eventReportInput(day, nil))
	lunch := eventLineByTitle(t, r.Events, "Обед")
	if lunch.Source != EventByDeclined || lunch.Minutes != 0 {
		t.Fatalf("lunch the user said he has not started: %+v", lunch)
	}
	if n := hourMinutes(r, "14:00", ClassNeutral); n != 0 {
		t.Fatalf("declined lunch is not painted as neutral time: %d", n)
	}
	if r.NeutralMinutes != 30+70+30 || r.SportMinutes != 0 {
		t.Fatalf("the unstarted gym chain stays on the plan and is not sport: neutral %d, sport %d", r.NeutralMinutes, r.SportMinutes)
	}
	if !strings.Contains(RenderDayReport(r).Facts, "Обед — старт не подтверждён") {
		t.Fatal("the facts say the lunch start was not confirmed")
	}
}

func TestDayReportPlanOnlyEventsAddNoLine(t *testing.T) {
	day := realizedDay(nil, nil, nil)
	r := BuildDayReport(eventReportInput(day, nil))
	if len(r.Events) != 4 {
		t.Fatalf("four offline events by plan: %+v", r.Events)
	}
	for _, l := range r.Events {
		if l.Source != EventByPlan {
			t.Fatalf("nothing started, everything by plan: %+v", l)
		}
	}
	if strings.Contains(RenderDayReport(r).Facts, "События по факту") {
		t.Fatal("a plan-only day gets no events line")
	}
}

func TestDayReportWaitsForTheBandAfterAConfirmedStart(t *testing.T) {
	events := reportGymDay()
	day := EventDay{Day: evAt(0, 0), Events: events}
	day.Phases = RealizeEvents(RealizeInput{
		Day: day.Day, Events: events, Facts: []EventFact{{TaskID: "prep", Start: evAt(6, 50)}}, Now: evAt(7, 40), Grace: 30 * time.Minute,
	})
	in := eventReportInput(day, nil)
	in.To = evAt(7, 40)
	r := BuildDayReport(in)
	g := eventLineByTitle(t, r.Events, "Зал")
	if !g.Open || g.From != "07:20" || g.To != "07:40" || g.Source != EventByChain {
		t.Fatalf("the gym runs now while the band has not synced: %+v", g)
	}
	for _, l := range r.Events {
		if l.Title == "Дорога из зала" {
			t.Fatalf("the road has not come yet: %+v", l)
		}
	}
	if !strings.Contains(RenderDayReport(r).Facts, "07:20–сейчас Зал (сдвинуто за фактом)") {
		t.Fatalf("open gym in facts:\n%s", RenderDayReport(r).Facts)
	}
}

func TestDayReportRoadAfterAnUnsyncedGymIsUnknown(t *testing.T) {
	day := realizedDay([]EventFact{{TaskID: "prep", Start: evAt(6, 50)}}, nil, nil)
	r := BuildDayReport(eventReportInput(day, nil))
	g := eventLineByTitle(t, r.Events, "Зал")
	if g.Open || g.From != "07:20" || g.To != "08:30" {
		t.Fatalf("without the band the gym keeps its planned length after the confirmed start: %+v", g)
	}
	road := eventLineByTitle(t, r.Events, "Дорога из зала")
	if road.Source != EventByPending || road.Minutes != 0 {
		t.Fatalf("the road time is unknown until the gym end is known: %+v", road)
	}
	if !strings.Contains(RenderDayReport(r).Facts, "Дорога из зала — время пока не известно") {
		t.Fatalf("facts:\n%s", RenderDayReport(r).Facts)
	}
}
