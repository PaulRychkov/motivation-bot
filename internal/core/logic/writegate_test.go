package logic

import (
	"testing"
	"time"
)

func TestNightIsJudgedByTheDayHeLives(t *testing.T) {
	day := func(hour, minute int) time.Time { return time.Date(2026, 12, 9, hour, minute, 0, 0, time.UTC) }
	woke := DayWake{At: day(11, 0), Source: WakeByActivity}
	plan := DayWake{At: day(6, 0), Source: WakeByPlan}
	cases := []struct {
		name   string
		now    time.Time
		sign   time.Time
		wake   DayWake
		topic  string
		reason string
	}{
		{"asleep in the morning", day(6, 40), day(1, 30), plan, TopicEventQuestion, HeldAsleep},
		{"a fresh sign", day(6, 40), day(6, 20), plan, TopicEventQuestion, ""},
		{"up since eleven", day(14, 0), day(11, 30), woke, TopicDayReport, ""},
		{"no data by the afternoon", day(17, 0), day(1, 30), plan, TopicDeadline, ""},
		{"the evening", day(22, 0), day(19, 0), plan, TopicDayReport, ""},
		{"late at night", day(23, 30), day(22, 0), woke, TopicDayReport, HeldAbed},
		{"still up at night", day(2, 0), day(1, 50), plan, TopicDayReport, ""},
		{"the morning plan waits for the waking", day(6, 0), day(5, 50), plan, TopicMorningPlan, HeldAsleep},
		{"the morning plan after the waking", day(11, 5), day(11, 0), woke, TopicMorningPlan, ""},
		{"the morning plan needs him here", day(14, 0), day(11, 30), woke, TopicMorningPlan, HeldAway},
	}
	for _, c := range cases {
		p := Presence{Tracked: true, LastSign: c.sign, Wake: c.wake}
		if got := p.Night(c.now, c.now.Hour()*60+c.now.Minute(), c.topic); got != c.reason {
			t.Errorf("%s: %q, want %q", c.name, got, c.reason)
		}
	}
	if got := (Presence{}).Night(day(4, 0), 240, TopicPing); got != "" {
		t.Errorf("nothing tracks him, nothing to judge by: %q", got)
	}
}

func TestEveryMessageHasATopic(t *testing.T) {
	for _, c := range []struct {
		kind, reason string
		staged       bool
		want         string
	}{
		{"morning_plan", "", false, TopicMorningPlan},
		{"deadline_reminder", "", true, TopicMeeting},
		{"deadline_reminder", "дедлайн задачи", false, TopicDeadline},
		{"question", "phone_limit", false, TopicPhoneDistraction},
		{"question", "activity_recent", false, TopicPhoneDistraction},
		{"question", "stall_nudge", false, TopicIdleNudge},
		{"free_ping", "", false, TopicPing},
	} {
		got := MessageTopic(c.kind, c.reason, c.staged)
		if got != c.want || !KnownTopic(got) {
			t.Errorf("%s/%s: %q, want %q", c.kind, c.reason, got, c.want)
		}
	}
}

func TestARefusalIsNotANotYet(t *testing.T) {
	for said, refused := range map[string]bool{
		"не пойду": true, "Нет, не пойду.": true, "отмена": true, "пропустил тренировку": true, "сегодня не пойду в зал": true,
		"не сегодня": true, "пока не пойду": false, "ещё нет": false, "нет": false, "да": false,
		"не пойду пешком а поеду": false, "отмени напоминание про диплом": false,
	} {
		if got := ParseRefusal(said); got != refused {
			t.Errorf("%q: %v", said, got)
		}
	}
}
