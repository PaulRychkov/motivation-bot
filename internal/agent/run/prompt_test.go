package run

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestThePromptNamesOnlyTheScheduledMessagesThatGoOut(t *testing.T) {
	svc, _, _ := stand(t, &fakeCore{})
	profile := models.ChatProfile{Timezone: "Europe/Moscow", MorningPlanMin: 360, EveningReviewMin: 1200, DefaultTone: "neutral"}
	for _, dayReport := range []bool{true, false} {
		svc.Cfg = config.Config{DayReportEnabled: dayReport, DayReportMin: 1320}
		prompt := svc.buildSystemPrompt(profile, nil, false)
		if strings.Contains(prompt, "Вечерний итог: 20:00") == dayReport || strings.Contains(prompt, "Отчёт о дне: 22:00") != dayReport {
			t.Fatalf("day report %v: the profile section names the wrong messages", dayReport)
		}
	}
}
