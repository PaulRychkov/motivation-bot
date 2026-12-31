package logic

import (
	"strings"
	"testing"
	"time"
)

func offlineLines(segs []OfflineSegment) string {
	var out []string
	for _, s := range segs {
		out = append(out, s.StartedAt.In(eventLoc).Format("15:04")+"-"+s.EndedAt.In(eventLoc).Format("15:04")+" "+s.Activity+" "+s.Kind+" "+s.Category)
	}
	return strings.Join(out, "; ")
}

func withWorkouts(d EventDay, workouts ...HealthSession) EventDay {
	d.Workouts = workouts
	return d
}

func TestOfflineSegmentsOfTheGymMorning(t *testing.T) {
	w := workout(evAt(7, 10), evAt(8, 20))
	d := withWorkouts(gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 45)}, {TaskID: "work", Start: evAt(10, 0)}}, []HealthSession{w}, evAt(12, 0), nil), w)
	got := offlineLines(d.OfflineSegments(evAt(24, 0)))
	want := "06:45-07:10 Сборы в зал unplanned other; 07:10-08:20 Зал useful sport; 08:20-08:50 Дорога из зала unplanned other"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, s := range d.OfflineSegments(evAt(24, 0)) {
		if s.Activity == "Зал" && (s.TaskID != "gym" || s.Detail != "По данным браслета: силовая") {
			t.Fatalf("gym segment %+v", s)
		}
	}
}

func TestOfflineSegmentsCountAWorkoutOutsideThePlan(t *testing.T) {
	gym, run := workout(evAt(7, 10), evAt(8, 20)), workout(evAt(19, 0), evAt(19, 40))
	run.Exercise = "running"
	d := withWorkouts(gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{gym, run}, evAt(21, 0), nil), gym, run)
	got := offlineLines(d.OfflineSegments(evAt(24, 0)))
	if !strings.Contains(got, "19:00-19:40 Тренировка useful sport") || strings.Count(got, "sport") != 2 {
		t.Fatalf("the evening run is useful activity of its own: %s", got)
	}

	alone := EventDay{Day: evAt(0, 0), Workouts: []HealthSession{run}}
	if got := offlineLines(alone.OfflineSegments(evAt(24, 0))); got != "19:00-19:40 Тренировка useful sport" {
		t.Fatalf("a workout counts on a day without events: %s", got)
	}
}

func TestOfflineSegmentsNeverOverlap(t *testing.T) {
	band, phone := workout(evAt(7, 10), evAt(8, 20)), workout(evAt(7, 15), evAt(8, 25))
	d := withWorkouts(gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, []HealthSession{band, phone}, evAt(12, 0), nil), band, phone)
	segs := d.OfflineSegments(evAt(24, 0))
	for i := 1; i < len(segs); i++ {
		if segs[i].StartedAt.Before(segs[i-1].EndedAt) {
			t.Fatalf("overlap: %s", offlineLines(segs))
		}
	}
	if got := offlineLines(segs); !strings.Contains(got, "08:20-08:25 Тренировка") || !strings.Contains(got, "08:25-08:50 Дорога") {
		t.Fatalf("every minute belongs to the better known activity: %s", got)
	}
}

func TestOfflineSegmentsLeaveOutWhatIsStillGoingOn(t *testing.T) {
	d := gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 40)}}, nil, evAt(7, 30), nil)
	if got := offlineLines(d.OfflineSegments(evAt(24, 0))); got != "06:40-07:10 Сборы в зал unplanned other" {
		t.Fatalf("the gym is not over yet: %s", got)
	}
}

func TestOfflineSegmentsAreCutAtMidnight(t *testing.T) {
	night := workout(evAt(-1, 30), evAt(0, 45))
	d := EventDay{Day: evAt(0, 0), Workouts: []HealthSession{night}}
	segs := d.OfflineSegments(evAt(24, 0))
	if len(segs) != 1 || !segs[0].StartedAt.Equal(evAt(0, 0)) || !segs[0].EndedAt.Equal(evAt(0, 45)) {
		t.Fatalf("only the part of this day: %s", offlineLines(segs))
	}
}

func TestRealizeTakesEveryReportedTime(t *testing.T) {
	end := evAt(8, 0)
	got := RealizeEvents(RealizeInput{
		Day: evAt(0, 0), Events: gymDay()[:3], Now: evAt(12, 0),
		Facts: []EventFact{{TaskID: "prep", Start: evAt(6, 0)}, {TaskID: "gym", Start: evAt(6, 50), End: &end}},
	})
	assertPhase(t, phaseByID(t, got, "prep"), evAt(6, 0), evAt(6, 50), false)
	assertPhase(t, phaseByID(t, got, "gym"), evAt(6, 50), evAt(8, 0), false)
	assertPhase(t, phaseByID(t, got, "road"), evAt(8, 0), evAt(8, 30), false)
}

func TestRealizeGymStartNamedByTheUserMatchesTheBand(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day: evAt(0, 0), Events: gymDay()[:3], Now: evAt(12, 0),
		Facts:    []EventFact{{TaskID: "gym", Start: evAt(6, 0)}},
		Workouts: []HealthSession{workout(evAt(5, 52), evAt(6, 58))},
	})
	assertPhase(t, phaseByID(t, got, "gym"), evAt(5, 52), evAt(6, 58), false)
}

func TestRealizeDoesNotStretchTheGymToAnEveningWorkout(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day: evAt(0, 0), Events: gymDay()[:3], Now: evAt(21, 0), Grace: 30 * time.Minute,
		Facts:    []EventFact{{TaskID: "prep", Start: evAt(6, 40)}},
		Workouts: []HealthSession{workout(evAt(19, 0), evAt(19, 40))},
	})
	assertPhase(t, phaseByID(t, got, "prep"), evAt(6, 40), evAt(7, 10), false)
	assertPhase(t, phaseByID(t, got, "gym"), evAt(7, 10), evAt(8, 20), false)
}

func TestRealizeSkipsWhatDidNotHappen(t *testing.T) {
	got := RealizeEvents(RealizeInput{
		Day: evAt(0, 0), Events: gymDay()[:3], Now: evAt(12, 0),
		Facts:     []EventFact{{TaskID: "prep", Start: evAt(6, 40)}},
		Cancelled: map[string]bool{"gym": true},
	})
	if len(got) != 1 || got[0].TaskID != "prep" {
		t.Fatalf("only the preparation happened: %+v", got)
	}
	d := EventDay{Day: evAt(0, 0), Events: gymDay()[:3], Phases: got, Declined: map[string]bool{"gym": true}}
	if title, busy := d.Busy(evAt(7, 30)); busy {
		t.Fatalf("there is no gym today, got %q", title)
	}
}

func TestDeclinedStartHoldsTheRestOfTheChain(t *testing.T) {
	d := gymEventDay(nil, nil, evAt(7, 30), map[string]bool{"prep": true})
	if title, busy := d.Busy(evAt(7, 30)); busy {
		t.Fatalf("the preparation has not started, so the gym has not either: %q", title)
	}
	if _, busy := d.Busy(evAt(14, 30)); !busy {
		t.Fatal("lunch is another chain")
	}
}

func TestFindEvent(t *testing.T) {
	d := EventDay{Events: gymDay()}
	for title, want := range map[string]string{"Зал": "gym", "зал ": "gym", "сборы": "prep", "обед": "lunch", "зала": "road", "баня": ""} {
		e, ok := d.FindEvent("", title)
		if e.TaskID != want || ok != (want != "") {
			t.Errorf("FindEvent(%q) = %q %v, want %q", title, e.TaskID, ok, want)
		}
	}
	if e, ok := d.FindEvent("road", "Зал"); !ok || e.TaskID != "road" {
		t.Fatalf("the id wins: %+v", e)
	}
}

func TestThePlanHeSleptThroughIsNotAhead(t *testing.T) {
	night := func(until time.Time) []HealthSession {
		return []HealthSession{{Kind: PhoneSleep, RecordID: "n", Start: evAt(1, 0), End: until}}
	}
	facts := func(d EventDay, health []HealthSession) string {
		return strings.Join(DayFacts(d, health, "2026-12-11", eventLoc), "\n")
	}
	quiet := EventDay{Day: evAt(0, 0), Events: gymDay()}
	got := facts(quiet, night(evAt(7, 40)))
	for _, part := range []string{"Проспано начало: Сборы в зал 06:40–07:10, Зал 07:10–08:20", "Он спал до 07:40", "занимают 2 ч 10 мин"} {
		if !strings.Contains(got, part) {
			t.Errorf("no %q in\n%s", part, got)
		}
	}
	if strings.Contains(got, "Обед") {
		t.Errorf("lunch is still ahead:\n%s", got)
	}
	known := evAt(13, 2)
	const later = "была ли тренировка в другое время — неизвестно: с браслета они известны только по 13:02"
	behind := quiet
	behind.AsOf, behind.BandUntil = evAt(23, 2), &known
	if got := facts(behind, night(evAt(7, 40))); !strings.Contains(got, later) {
		t.Errorf("a missed plan is told as a day without a workout:\n%s", got)
	}
	upToDate := behind
	upToDate.AsOf = evAt(13, 30)
	if got := facts(upToDate, night(evAt(7, 40))); strings.Contains(got, later) {
		t.Errorf("the band has told everything:\n%s", got)
	}
	firstSign := quiet
	firstSign.Wake = DayWake{At: evAt(7, 50), Source: WakeByActivity}
	got = facts(firstSign, nil)
	for _, part := range []string{"Проспано начало: Сборы в зал 06:40–07:10, Зал 07:10–08:20", "впервые за день взял в 07:50, похоже, до этого спал"} {
		if !strings.Contains(got, part) {
			t.Errorf("no %q in\n%s", part, got)
		}
	}
	byPlan := quiet
	byPlan.Wake = DayWake{At: evAt(7, 50), Source: WakeByPlan}
	early := quiet
	early.Wake = DayWake{At: evAt(6, 20), Source: WakeByActivity}
	told := quiet
	told.Phases = []RealizedPhase{{TaskID: "gym", Title: "Зал", Start: evAt(9, 0), End: evAt(10, 0)}}
	trained := quiet
	trained.Workouts = []HealthSession{workout(evAt(9, 0), evAt(10, 0))}
	for name, facts := range map[string]string{
		"awake in time":  facts(quiet, night(evAt(6, 10))),
		"no night known": facts(quiet, nil),
		"wake unknown":   facts(byPlan, nil),
		"up before it":   facts(early, nil),
		"already begun":  facts(told, night(evAt(7, 40))),
		"trained later":  facts(trained, night(evAt(7, 40))),
	} {
		if strings.Contains(facts, "Проспано") {
			t.Errorf("%s:\n%s", name, facts)
		}
	}
}

func TestDayFactsAndDataStatus(t *testing.T) {
	w := workout(evAt(7, 10), evAt(8, 20))
	sleep := HealthSession{Kind: PhoneSleep, RecordID: "n", Start: evAt(-1, 0), End: evAt(6, 10)}
	d := withWorkouts(gymEventDay([]EventFact{{TaskID: "prep", Start: evAt(6, 45)}}, []HealthSession{w}, evAt(12, 0), map[string]bool{"lunch": true}), w)
	facts := strings.Join(DayFacts(d, []HealthSession{sleep, w}, "2026-12-11", eventLoc), "\n")
	for _, part := range []string{"Сон 23:00–06:10, 7 ч 10 мин", "силовая 07:10–08:20", "Сборы в зал — 06:45–07:10 (старт подтверждён)", "Обед — не начато или не состоялось"} {
		if !strings.Contains(facts, part) {
			t.Errorf("facts must hold %q:\n%s", part, facts)
		}
	}

	in := DataStatusInput{Date: "2026-12-11", Now: evAt(12, 0), Location: eventLoc, PhoneSilent: time.Hour, LaptopKnown: true, LaptopTracking: true,
		Phone: &PhoneAppState{ReceivedAt: evAt(2, 0), Heartbeat: PhoneAppHeartbeat{Enabled: true, Checks: []PhoneAppCheck{
			{ID: "health_sleep_data", Title: "Сон с браслета", State: PhoneCheckWarn, Detail: "Mi Fitness 7 дней не записывал сон в Health Connect."},
			{ID: "health_workout_data", Title: "Тренировки с браслета", State: PhoneCheckWarn, Detail: "тренировок не было"},
		}}}}
	text := strings.Join(DataStatus(in), "\n")
	for _, part := range []string{"ноутбук: активность записывается", "телефон: молчит с 02:00", "сон: за эту ночь данных с браслета нет, Mi Fitness 7 дней не записывал сон в Health Connect"} {
		if !strings.Contains(text, part) {
			t.Errorf("status must hold %q:\n%s", part, text)
		}
	}
	if !strings.Contains(text, "телефон молчит, поэтому ни сон, ни тренировки до бота сейчас не дойдут") {
		t.Errorf("nothing comes through a silent phone:\n%s", text)
	}
	if !strings.Contains(text, "браслет: сон и тренировки не приходили ни разу") {
		t.Errorf("a band that never delivered must be named:\n%s", text)
	}
	band := evAt(-9, 27)
	in.BandLastSeen = &band
	if got := strings.Join(DataStatus(in), "\n"); !strings.Contains(got, "браслет: последние сон или тренировка пришли 10.12 15:27, были ли тренировки после этого — неизвестно") {
		t.Errorf("the last delivery of the band must be named:\n%s", got)
	}
	if strings.Contains(text, "тренировок не было") {
		t.Errorf("the sleep line is about sleep only:\n%s", text)
	}
	in.Phone.Heartbeat.Checks = []PhoneAppCheck{
		{ID: "health_sleep_data", Title: "Сон с браслета", State: PhoneCheckOK, Detail: "последний: 09.12 23:10–06:40"},
		{ID: "health_body_data", Title: "Вес и рост", State: PhoneCheckWarn, Detail: "в Health Connect нет ни веса, ни роста"},
		{ID: "band_sync", Title: "Передача с браслета", State: PhoneCheckWarn, Detail: "Mi Fitness не передавал данные браслета с 09.12 22:00: он передаёт их, только пока открыт"},
	}
	text = strings.Join(DataStatus(in), "\n")
	if !strings.Contains(text, "сон: за эту ночь данных с браслета нет, Mi Fitness не передавал данные браслета с 09.12 22:00: он передаёт их, только пока открыт") {
		t.Errorf("a band app that has not passed data on is the cause of the missing night:\n%s", text)
	}
	until := evAt(10, 32)
	in.Health, in.Phone.ReceivedAt, in.LaptopTracking, in.LaptopUntil = []HealthSession{sleep}, evAt(11, 50), false, &until
	text = strings.Join(DataStatus(in), "\n")
	for _, part := range []string{"сейчас выключен", "последняя запись в 10:32, что было позже — неизвестно", "последние в 11:50", "сон: данные с браслета есть"} {
		if !strings.Contains(text, part) {
			t.Errorf("status must hold %q:\n%s", part, text)
		}
	}
	if strings.Contains(text, "телефон молчит") {
		t.Errorf("the phone is in touch:\n%s", text)
	}
}

func TestTheUsualNightIsKnownFromTheLastOnes(t *testing.T) {
	in := DataStatusInput{Date: "2026-12-11", Now: evAt(12, 0), Location: eventLoc}
	for day := -4; day <= 0; day++ {
		in.Nights = append(in.Nights, HealthSession{Kind: PhoneSleep, Start: evAt(24*day+2, 10-day), End: evAt(24*day+10, 20-day)})
	}
	const usual = "обычно засыпает около 02:12, встаёт около 10:22 (середина за 5 последних ночей)"
	if got := strings.Join(DataStatus(in), "\n"); !strings.Contains(got, usual) {
		t.Errorf("status must hold %q:\n%s", usual, got)
	}
	in.Nights = in.Nights[:4]
	if got := strings.Join(DataStatus(in), "\n"); strings.Contains(got, "обычно") {
		t.Errorf("four nights are too few to call them usual:\n%s", got)
	}
}

func TestMissedEventsCountOnlyWithEvidence(t *testing.T) {
	events := gymDay()[:3]
	for i := range events {
		events[i].Missed = true
	}
	d := EventDay{Day: evAt(0, 0), Events: events}
	if title, busy := d.Busy(evAt(7, 30)); busy {
		t.Fatalf("nobody was at the gym by the plan alone: %q", title)
	}
	w := workout(evAt(16, 0), evAt(17, 0))
	d.Phases = RealizeEvents(RealizeInput{Day: d.Day, Events: events, Workouts: []HealthSession{w}, Now: evAt(23, 0)})
	d.Workouts = []HealthSession{w}
	if got := offlineLines(d.OfflineSegments(evAt(24, 0))); !strings.Contains(got, "16:00-17:00 Зал useful sport") {
		t.Fatalf("the band shows the gym took place: %s", got)
	}
}
