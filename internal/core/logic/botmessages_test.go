package logic

import (
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestBotMessageKindsSayWhatReallyGoesOut(t *testing.T) {
	p := models.ChatProfile{MorningPlanMin: 360, EveningReviewMin: 1200, FreePingDailyBudget: 3, MessagesOff: []string{TopicEventQuestion}}
	kinds := map[string]models.BotMessageKind{}
	for _, k := range BotMessageKinds(p, MessageRules{DayReport: true, DayReportMin: 1320, RestFromMin: 1200, RestUntilMin: 300, PhoneSilentMin: 60}) {
		kinds[k.Kind] = k
	}
	if len(kinds) != len(MessageTopics()) {
		t.Fatalf("every kind is listed: %+v", kinds)
	}
	if k := kinds[TopicEveningReview]; k.NotSent == "" || k.When != "" {
		t.Fatalf("the day report replaces the evening review: %+v", k)
	}
	if k := kinds[TopicDayReport]; !strings.Contains(k.When, "22:00") {
		t.Fatalf("day report time %+v", k)
	}
	if !kinds[TopicEventQuestion].Off || kinds[TopicMorningPlan].Off {
		t.Fatalf("switches %+v %+v", kinds[TopicEventQuestion], kinds[TopicMorningPlan])
	}
	if k := kinds[TopicIdleNudge]; !strings.Contains(k.When, "с 20:00 до 05:00 не пишет") {
		t.Fatalf("quiet window of the nudges: %+v", k)
	}
}
