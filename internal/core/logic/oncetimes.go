package logic

import (
	"slices"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var shiftableTopics = []string{TopicMorningPlan, TopicEveningReview, TopicDayReport}

func ShiftableTopic(topic string) bool { return slices.Contains(shiftableTopics, topic) }

func OnDay(p models.ChatProfile, times map[string]int) models.ChatProfile {
	if m, ok := times[TopicMorningPlan]; ok {
		p.MorningPlanMin = m
	}
	if m, ok := times[TopicEveningReview]; ok {
		p.EveningReviewMin = m
	}
	if m, ok := times[TopicDayReport]; ok {
		p.DayReportMin = &m
	}
	return p
}
