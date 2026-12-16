package run

import (
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

var Fallbacks = map[string]string{
	"fallback_morning_plan":      texts.FallbackBodies[models.KindMorningPlan],
	"fallback_evening_review":    texts.FallbackBodies[models.KindEveningReview],
	"fallback_deadline_reminder": texts.FallbackBodies[models.KindDeadlineReminder],
	"fallback_praise":            texts.FallbackBodies[models.KindPraise],
	"fallback_day_report":        texts.FallbackBodies[models.KindDayReport],
}
