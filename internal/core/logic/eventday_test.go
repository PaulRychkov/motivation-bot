package logic

import (
	"testing"
	"time"
)

func gymEventDay(facts []EventFact, workouts []HealthSession, now time.Time, declined map[string]bool) EventDay {
	events := gymDay()
	for i := range events {
		events[i].RequiresPomodoro = events[i].TaskID == "work"
	}
	day := evAt(0, 0)
	phases := RealizeEvents(RealizeInput{Day: day, Events: events, Facts: facts, Workouts: workouts, Now: now, Grace: 30 * time.Minute})
	return EventDay{Day: day, Events: events, Phases: phases, Declined: declined}
}

func TestBusyFollowsPlanUntilTheChainStarts(t *testing.T) {
	d := gymEventDay(nil, nil, evAt(6, 50), nil)
	if title, busy := d.Busy(evAt(6, 50)); !busy || title != "Сборы в зал" {
		t.Fatalf("by plan the gym preparation is on: %q %v", title, busy)
	}
	if _, busy := d.Busy(evAt(10, 30)); busy {
		t.Fatal("work with pomodoros is not an offline event")
	}
	if title, busy := d.Busy(evAt(14, 30)); !busy || title != "Обед" {
		t.Fatalf("lunch keeps the user busy too: %q %v", title, busy)
	}
}

func TestBusyMovesWithALateStart(t *testing.T) {
	now := evAt(8, 40)
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(7, 0)}}, []HealthSession{workout(evAt(7, 35), evAt(8, 45))}, now, nil)
	if title, busy := d.Busy(now); !busy || title != "Зал" {
		t.Fatalf("by plan the gym ended at 08:20, in fact it runs until 08:45: %q %v", title, busy)
	}
	later := evAt(9, 10)
	d = gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(7, 0)}}, []HealthSession{workout(evAt(7, 35), evAt(8, 45))}, later, nil)
	if title, busy := d.Busy(later); !busy || title != "Дорога из зала" {
		t.Fatalf("the road home follows the real end of the workout: %q %v", title, busy)
	}
}

func TestBusyEndsEarlyWhenTheWorkoutEndsEarly(t *testing.T) {
	now := evAt(8, 30)
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{workout(evAt(7, 10), evAt(7, 40))}, now, nil)
	if title, busy := d.Busy(now); busy {
		t.Fatalf("workout 07:10-07:40 and the road until 08:10: at 08:30 nothing is on, got %q", title)
	}
	end, ok := d.LastOfflineEnd(now)
	if !ok || !end.Equal(evAt(8, 10)) {
		t.Fatalf("last offline end %s %v, want 08:10", end.Format("15:04"), ok)
	}
}

func TestDeclinedEventDoesNotKeepBusy(t *testing.T) {
	d := gymEventDay(nil, nil, evAt(6, 50), map[string]bool{"prep": true})
	if _, busy := d.Busy(evAt(6, 50)); busy {
		t.Fatal("the user said he has not started the preparation")
	}
	if d.ChainRealized("prep") {
		t.Fatal("nothing has started yet")
	}
}

func TestChainRealizedCoversTheWholeChain(t *testing.T) {
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 45)}}, nil, evAt(6, 50), nil)
	for _, id := range []string{"prep", "gym", "road"} {
		if !d.ChainRealized(id) {
			t.Fatalf("%s belongs to the started chain", id)
		}
	}
	if d.ChainRealized("lunch") {
		t.Fatal("lunch is another chain")
	}
}

func TestLastUsefulCountsTheGym(t *testing.T) {
	now := evAt(9, 0)
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{workout(evAt(7, 10), evAt(8, 20))}, now, nil)
	last, ok := d.LastUseful(now)
	if !ok || !last.Equal(evAt(8, 20)) {
		t.Fatalf("the workout is useful activity until 08:20, got %s %v", last.Format("15:04"), ok)
	}
	during := evAt(7, 30)
	d = gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{workout(evAt(7, 10), evAt(8, 20))}, during, nil)
	if last, ok := d.LastUseful(during); !ok || !last.Equal(during) {
		t.Fatalf("during the workout useful activity is going on now, got %s %v", last.Format("15:04"), ok)
	}
}

func TestContradiction(t *testing.T) {
	now := evAt(12, 0)
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{workout(evAt(7, 10), evAt(8, 20))}, now, nil)
	if p, ok := d.Contradiction(evAt(6, 0), evAt(9, 0), now); !ok || p.TaskID == "" {
		t.Fatal("a stall from 06:00 to 09:00 is refuted by the gym")
	}
	if p, ok := d.Contradiction(evAt(7, 50), evAt(8, 0), now); !ok || p.TaskID != "gym" {
		t.Fatalf("a short rest claim at 08:00 falls inside the workout: %+v %v", p, ok)
	}
	if _, ok := d.Contradiction(evAt(9, 0), evAt(11, 0), now); ok {
		t.Fatal("nothing happened from 09:00 to 11:00")
	}
	if _, ok := d.Contradiction(evAt(8, 45), evAt(11, 0), now); ok {
		t.Fatal("five minutes of the road is too little to refute two hours")
	}
}

func TestParseYesNo(t *testing.T) {
	cases := map[string]string{
		"да": "yes", "Да, начал": "yes", "уже иду!": "yes", "+": "yes",
		"нет": "no", "Ещё нет": "no", "не начал": "no", "пока нет": "no",
		"": "", "что ты имеешь в виду под сборами в зал сегодня": "", "завтра": "",
	}
	for in, want := range cases {
		got, ok := ParseYesNo(in)
		if got != want || ok != (want != "") {
			t.Errorf("ParseYesNo(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
}

func TestQuestionCallbackRoundTrip(t *testing.T) {
	id := "3f1c0d57-8a7e-4b8e-9b55-0c1f3c6e9a11"
	data := QuestionCallback(id, "yes")
	if len(data) > 64 {
		t.Fatalf("callback data %d bytes, Telegram allows 64", len(data))
	}
	gotID, answer, ok := ParseQuestionCallback(data)
	if !ok || gotID != id || answer != "yes" {
		t.Fatalf("round trip: %q %q %v", gotID, answer, ok)
	}
	for _, bad := range []string{"", "q:", "q:id", "q:id:maybe", "x:id:yes"} {
		if _, _, ok := ParseQuestionCallback(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestAnUnnamedSpanFollowsWhatTheDayAlreadyKnows(t *testing.T) {
	day := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	at := func(minute int) time.Time { return day.Add(time.Duration(minute) * time.Minute) }
	gym, road := PlanEvent{TaskID: "gym", Title: "Зал", StartMin: 430, DurationMin: 70}, PlanEvent{TaskID: "road", Title: "Дорога из зала", StartMin: 500, DurationMin: 30}
	phase := func(e PlanEvent, from, to int, open bool, source string) RealizedPhase {
		return RealizedPhase{TaskID: e.TaskID, Title: e.Title, Start: at(from), End: at(to), Open: open, Source: source}
	}
	for name, tc := range map[string]struct {
		phases   []RealizedPhase
		now      int
		from, to int
		ok       bool
	}{
		"nothing is known":          {nil, 640, 500, 530, true},
		"the plan is not over":      {nil, 510, 0, 0, false},
		"the gym went on later":     {[]RealizedPhase{phase(gym, 580, 0, true, PhaseSourceConfirmed)}, 640, 0, 0, false},
		"the gym ended later":       {[]RealizedPhase{phase(gym, 540, 610, false, PhaseSourceConfirmed)}, 640, 0, 0, false},
		"the gym ended a bit later": {[]RealizedPhase{phase(gym, 432, 505, false, PhaseSourceConfirmed)}, 640, 500, 530, true},
		"the road follows the band": {[]RealizedPhase{phase(gym, 440, 520, false, PhaseSourceWorkout), phase(road, 520, 550, false, PhaseSourceChain)}, 640, 520, 550, true},
	} {
		d := EventDay{Day: day, Events: []PlanEvent{gym, road}, Phases: tc.phases}
		got, ok := d.LikelySpan(road, at(tc.now))
		if ok != tc.ok || ok && (!got.Start.Equal(at(tc.from)) || !got.End.Equal(at(tc.to))) {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}

	d := EventDay{Day: day, Events: []PlanEvent{gym, road}, Phases: []RealizedPhase{phase(gym, 540, 620, false, PhaseSourceWorkout), phase(road, 500, 530, false, PhaseSourceAssumed)}}
	if start, _ := d.StartBefore(road, at(640)); !start.Equal(at(620)) {
		t.Errorf("the road starts where the gym ended: %s", start)
	}
}
