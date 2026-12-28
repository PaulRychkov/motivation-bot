package logic

import (
	"slices"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	TopicMorningPlan      = "morning_plan"
	TopicEveningReview    = "evening_review"
	TopicDayReport        = "day_report"
	TopicPraise           = "praise"
	TopicDeadline         = "deadline"
	TopicMeeting          = "meeting"
	TopicEventQuestion    = "event_question"
	TopicWorkoutSurvey    = "workout_survey"
	TopicPhoneApp         = "phone_app"
	TopicPhoneDistraction = "phone_distraction"
	TopicIdleNudge        = "idle_nudge"
	TopicPing             = "ping"
)

var messageTopics = []string{
	TopicMorningPlan, TopicEveningReview, TopicDayReport, TopicPraise, TopicDeadline, TopicMeeting,
	TopicEventQuestion, TopicWorkoutSurvey, TopicPhoneApp, TopicPhoneDistraction, TopicIdleNudge, TopicPing,
}

func MessageTopics() []string { return slices.Clone(messageTopics) }

func KnownTopic(topic string) bool { return slices.Contains(messageTopics, topic) }

func MessageTopic(kind, reason string, staged bool) string {
	switch kind {
	case models.KindMorningPlan:
		return TopicMorningPlan
	case models.KindEveningReview:
		return TopicEveningReview
	case models.KindDayReport:
		return TopicDayReport
	case models.KindPraise:
		return TopicPraise
	case models.KindDeadlineReminder:
		if staged {
			return TopicMeeting
		}
		return TopicDeadline
	}
	switch reason {
	case "phone_limit", "activity_recent":
		return TopicPhoneDistraction
	case "work_nudge", "stall_nudge", "laptop_rest":
		return TopicIdleNudge
	}
	return TopicPing
}

const (
	AwakeRecently = 45 * time.Minute

	abedFromMin      = 23 * 60
	abedUntilMin     = 3 * 60
	upByDaytimeMin   = 16 * 60
	morningAnywayMin = 12 * 60

	HeldAsleep = "ты ещё не проснулся"
	HeldAbed   = "ты уже лёг"
	HeldAway   = "жду, когда ты появишься"
)

type Presence struct {
	Tracked  bool
	LastSign time.Time
	Wake     DayWake
}

func (p Presence) Recent(now time.Time) bool {
	return !p.LastSign.IsZero() && now.Sub(p.LastSign) <= AwakeRecently
}

func (p Presence) woke(now time.Time) bool {
	return (p.Wake.Source == WakeBySleep || p.Wake.Source == WakeByActivity) && !p.Wake.At.After(now)
}

func (p Presence) Night(now time.Time, localMin int, topic string) string {
	if !p.Tracked {
		return ""
	}
	recent := p.Recent(now)
	if topic == TopicMorningPlan {
		switch {
		case !p.woke(now) && localMin < morningAnywayMin:
			return HeldAsleep
		case !recent:
			return HeldAway
		}
	}
	switch {
	case recent:
		return ""
	case localMin >= abedFromMin || localMin < abedUntilMin:
		return HeldAbed
	case p.woke(now) || localMin >= upByDaytimeMin:
		return ""
	}
	return HeldAsleep
}

func SwitchedOff(current []string, switches map[string]bool) []string {
	out := []string{}
	for _, topic := range messageTopics {
		on, told := switches[topic]
		if (told && !on) || (!told && slices.Contains(current, topic)) {
			out = append(out, topic)
		}
	}
	return out
}
