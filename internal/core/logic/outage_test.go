package logic

import (
	"strings"
	"testing"
	"time"
)

func TestTheBotsOwnOutageIsNotCountedAsThePhonesSilence(t *testing.T) {
	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }
	down := Outage{Silence: Silence{From: at(20, 9), To: at(22, 16)}}
	for name, tc := range map[string]struct {
		silence Silence
		left    []Silence
	}{
		"inside":        {Silence{at(20, 11), at(22, 16)}, nil},
		"began before":  {Silence{at(20, 5), at(22, 16)}, []Silence{{at(20, 5), at(20, 9)}}},
		"lasted longer": {Silence{at(20, 9), at(22, 20)}, []Silence{{at(22, 16), at(22, 20)}}},
		"elsewhere":     {Silence{at(23, 1), at(23, 5)}, []Silence{{at(23, 1), at(23, 5)}}},
	} {
		got := WithoutOutages([]Silence{tc.silence}, []Outage{down}, time.Hour)
		if len(got) != len(tc.left) || len(got) > 0 && got[0] != tc.left[0] {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestReportsMissedInAnOutageAreNamedByDay(t *testing.T) {
	loc := time.FixedZone("", 5*3600)
	down := Outage{Silence: Silence{From: time.Date(2026, 12, 20, 9, 0, 0, 0, loc), To: time.Date(2026, 12, 22, 16, 0, 0, 0, loc)}}
	if got := MissedReportDates([]Outage{down}, 22*60, down.To.Add(time.Hour), loc); len(got) != 0 {
		t.Fatalf("the outage is explained first: %v", got)
	}
	down.Told = true
	if got := strings.Join(MissedReportDates([]Outage{down}, 22*60, down.To.Add(time.Hour), loc), " "); got != "2026-12-20 2026-12-21" {
		t.Fatalf("missed %q", got)
	}
	if got := MissedReportDates([]Outage{down}, 22*60, down.To.Add(30*time.Hour), loc); len(got) != 0 {
		t.Fatalf("a day later they are old news: %v", got)
	}
}

func TestThePhoneIsBlamedOnlyForItsOwnSilence(t *testing.T) {
	loc := time.FixedZone("", 5*3600)
	now := time.Date(2026, 12, 22, 16, 25, 0, 0, loc)
	st := &PhoneAppState{Heartbeat: PhoneAppHeartbeat{Enabled: true}, ReceivedAt: now.Add(-55 * time.Hour), ServedSince: now.Add(-2 * time.Minute)}
	if got := PhoneAppNotices(st, PhoneAppAlerts{}, now, time.Hour, loc); len(got) != 0 {
		t.Fatalf("the bot itself was down: %+v", got)
	}
	later := now.Add(3 * time.Hour)
	got := PhoneAppNotices(st, PhoneAppAlerts{}, later, time.Hour, loc)
	if len(got) != 1 || !strings.Contains(got[0].Text, "не выходило на связь с 16:23 (3 ч 02 мин)") {
		t.Fatalf("still silent after the bot is back: %+v", got)
	}
}

func TestAStoppedFocusThatKeptSendingIsNotCalledDown(t *testing.T) {
	loc := time.FixedZone("", 5*3600)
	back := time.Date(2026, 12, 22, 16, 34, 0, 0, loc)
	since := back.Add(-55 * time.Hour)
	hb := PhoneAppHeartbeat{Enabled: true, Pending: 297, LastErrorAt: back.Add(-10 * time.Minute).UTC().Format(time.RFC3339),
		Exits: []PhoneAppExit{{At: back.Add(-44 * time.Hour).UTC().Format(time.RFC3339), Reason: "остановлено системой", Text: "остановлено системой"}}}
	text, _ := recoveryText(&PhoneAppState{Heartbeat: hb, ReceivedAt: back}, &since, back, loc)
	if strings.Contains(text, "не давал") || !strings.Contains(text, keptCollecting) {
		t.Fatalf("Focus was trying to send all along: %q", text)
	}
}

func TestPuttingOffWithoutATimeIsADeferral(t *testing.T) {
	for _, said := range []string{"не сейчас", "Позже", "давай потом", "пока занят", "чуть попозже."} {
		if got, ok := ParsePutOff(said); !ok || got.ResumeAt(600) != 600+putOffMin {
			t.Errorf("%q: %+v %v", said, got, ok)
		}
	}
	for _, said := range []string{"", "не пойду", "ещё нет", "а потом что?", "потом расскажу тебе как прошла тренировка", "начал"} {
		if got, ok := ParsePutOff(said); ok {
			t.Errorf("%q is not a deferral: %+v", said, got)
		}
	}
}
