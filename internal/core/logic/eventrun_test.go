package logic

import (
	"testing"
	"time"
)

var eventLoc = time.FixedZone("UTC+5", 5*3600)

func evAt(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, eventLoc) }

func gymDay() []PlanEvent {
	return []PlanEvent{
		{TaskID: "prep", Title: "Сборы в зал", StartMin: 400, DurationMin: 30, ActivityKind: ActivityUnplanned, ConfirmStart: true},
		{TaskID: "gym", Title: "Зал", StartMin: 430, DurationMin: 70, ActivityKind: ActivityUseful, MeasuredBy: MeasuredByWorkout},
		{TaskID: "road", Title: "Дорога из зала", StartMin: 500, DurationMin: 30, ActivityKind: ActivityUnplanned},
		{TaskID: "work", Title: "Работа", StartMin: 600, DurationMin: 540, ActivityKind: ActivityUseful},
		{TaskID: "lunch", Title: "Обед", StartMin: 840, DurationMin: 60, ActivityKind: ActivityRest},
	}
}

func workout(start, end time.Time) HealthSession {
	return HealthSession{Kind: PhoneWorkout, RecordID: start.Format(time.RFC3339), Start: start, End: end, Exercise: "strength_training"}
}

func phaseByID(t *testing.T, phases []RealizedPhase, id string) RealizedPhase {
	t.Helper()
	for _, p := range phases {
		if p.TaskID == id {
			return p
		}
	}
	t.Fatalf("no phase for %s in %+v", id, phases)
	return RealizedPhase{}
}

func assertPhase(t *testing.T, p RealizedPhase, start, end time.Time, open bool) {
	t.Helper()
	if !p.Start.Equal(start) || !p.End.Equal(end) || p.Open != open {
		t.Fatalf("%s: got %s-%s open=%v, want %s-%s open=%v", p.TaskID, p.Start.Format("15:04"), p.End.Format("15:04"), p.Open, start.Format("15:04"), end.Format("15:04"), open)
	}
}

func TestEventChainsGroupsContiguousEvents(t *testing.T) {
	chains := EventChains(gymDay())
	if len(chains) != 3 {
		t.Fatalf("want 3 chains, got %d: %+v", len(chains), chains)
	}
	if len(chains[0]) != 3 || chains[0][0].TaskID != "prep" || chains[0][2].TaskID != "road" {
		t.Fatalf("first chain: %+v", chains[0])
	}
}

func TestRealizeNothingWithoutEvidence(t *testing.T) {
	got := RealizeEvents(RealizeInput{Day: evAt(0, 0), Events: gymDay(), Now: evAt(12, 0)})
	if len(got) != 0 {
		t.Fatalf("plan alone must not realize anything, got %+v", got)
	}
}

func TestRealizeInfersChainFromLateWorkout(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day:      evAt(0, 0),
		Events:   gymDay(),
		Workouts: []HealthSession{workout(evAt(16, 29), evAt(17, 16))},
		Now:      evAt(18, 0),
	})
	if len(got) != 3 {
		t.Fatalf("want 3 phases, got %+v", got)
	}
	assertPhase(t, phaseByID(t, got, "prep"), evAt(15, 59), evAt(16, 29), false)
	assertPhase(t, phaseByID(t, got, "gym"), evAt(16, 29), evAt(17, 16), false)
	assertPhase(t, phaseByID(t, got, "road"), evAt(17, 16), evAt(17, 46), false)
	if k := phaseByID(t, got, "road").ActivityKind; k != ActivityUnplanned {
		t.Fatalf("road kind %q", k)
	}
}

func TestRealizeConfirmedStartKeepsPrepUntilWorkout(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day:      evAt(0, 0),
		Events:   gymDay(),
		Facts:    []EventFact{{TaskID: "prep", Start: evAt(16, 0)}},
		Workouts: []HealthSession{workout(evAt(16, 29), evAt(17, 16))},
		Now:      evAt(17, 30),
	})
	assertPhase(t, phaseByID(t, got, "prep"), evAt(16, 0), evAt(16, 29), false)
	assertPhase(t, phaseByID(t, got, "gym"), evAt(16, 29), evAt(17, 16), false)
	assertPhase(t, phaseByID(t, got, "road"), evAt(17, 16), evAt(17, 30), true)
}

func TestRealizeWaitsForBandDuringGrace(t *testing.T) {
	in := RealizeInput{
		Day:    evAt(0, 0),
		Events: gymDay(),
		Facts:  []EventFact{{TaskID: "prep", Start: evAt(16, 0)}},
		Grace:  45 * time.Minute,
	}
	in.Now = evAt(17, 30)
	got := RealizeEvents(in)
	assertPhase(t, phaseByID(t, got, "gym"), evAt(16, 30), evAt(17, 30), true)
	for _, p := range got {
		if p.TaskID == "road" {
			t.Fatalf("road must wait for the workout end, got %+v", p)
		}
	}
	if _, busy := BusyPhase(got, in.Now); !busy {
		t.Fatal("person is busy while the band has not reported the workout")
	}
	in.Now = evAt(18, 30)
	got = RealizeEvents(in)
	if _, busy := BusyPhase(got, in.Now); busy {
		t.Fatalf("grace is over, not busy any more: %+v", got)
	}
}

func TestRealizeChatFactWithoutWorkout(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day:    evAt(0, 0),
		Events: gymDay(),
		Facts:  []EventFact{{TaskID: "work", Start: evAt(11, 15)}},
		Now:    evAt(12, 0),
	})
	if len(got) != 1 {
		t.Fatalf("want only work, got %+v", got)
	}
	assertPhase(t, got[0], evAt(11, 15), evAt(12, 0), true)
}

func TestRealizeExplicitEndShiftsFollowers(t *testing.T) {
	end := evAt(16, 20)
	got := RealizeEvents(RealizeInput{
		Day:      evAt(0, 0),
		Events:   gymDay()[:3],
		Facts:    []EventFact{{TaskID: "gym", Start: evAt(15, 0), End: &end}},
		Workouts: nil,
		Now:      evAt(19, 0),
	})
	assertPhase(t, phaseByID(t, got, "gym"), evAt(15, 0), evAt(16, 20), false)
	assertPhase(t, phaseByID(t, got, "road"), evAt(16, 20), evAt(16, 50), false)
}

func TestRealizeIgnoresWorkoutBeforeConfirmedStart(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day:      evAt(0, 0),
		Events:   gymDay(),
		Facts:    []EventFact{{TaskID: "prep", Start: evAt(16, 0)}},
		Workouts: []HealthSession{workout(evAt(7, 0), evAt(7, 40)), workout(evAt(16, 29), evAt(17, 16))},
		Now:      evAt(18, 0),
	})
	assertPhase(t, phaseByID(t, got, "gym"), evAt(16, 29), evAt(17, 16), false)
}

func TestLatestRealizedEnd(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day:      evAt(0, 0),
		Events:   gymDay(),
		Workouts: []HealthSession{workout(evAt(16, 29), evAt(17, 16))},
		Now:      evAt(18, 0),
	})
	end, ok := LatestRealizedEnd(got, evAt(18, 0))
	if !ok || !end.Equal(evAt(17, 46)) {
		t.Fatalf("latest end %v %v", end, ok)
	}
}

func TestPlanEventsFromTaskMaps(t *testing.T) {
	byID := map[string]map[string]any{
		"a": {"title": "Сборы", "start_time_minutes": 400.0, "estimated_duration_minutes": 30.0, "activity_kind": "unplanned", "confirm_start": true},
		"b": {"title": "Зал", "start_time_minutes": 430.0, "estimated_duration_minutes": 70.0, "activity_kind": "", "measured_by": "workout"},
		"c": {"title": "Почта"},
	}
	occs := []map[string]any{{"task_id": "b"}, {"task_id": "a"}, {"task_id": "c"}, {"task_id": "a"}}
	got := PlanEventsFrom(byID, occs, nil)
	if len(got) != 2 || got[0].TaskID != "a" || !got[0].ConfirmStart || got[1].ActivityKind != ActivityUseful || !got[1].Measured() {
		t.Fatalf("%+v", got)
	}
}
