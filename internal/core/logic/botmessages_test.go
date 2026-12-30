package logic

import (
	"slices"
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

func TestQuietHoursNameWhatTheyHide(t *testing.T) {
	start, end := 23*60, 8*60
	p := models.ChatProfile{MorningPlanMin: 6 * 60, QuietStartMin: &start, QuietEndMin: &end}
	rules := MessageRules{DayReport: true, DayReportMin: 22 * 60, MeetingLeadMin: 15, MeetingMaxMin: 240}
	events := []PlanEvent{
		{Title: "Сборы", StartMin: 6*60 + 40, DurationMin: 30, ConfirmStart: true},
		{Title: "Обед", StartMin: 14 * 60, DurationMin: 60},
		{Title: "Подъём", StartMin: 8*60 + 5, DurationMin: 5},
	}
	want := []string{"утренний план в 06:00 — придёт только после 08:00", "напоминание о деле «Сборы» в 06:40", "напоминание о деле «Подъём» в 08:05"}
	if got := QuietedMessages(p, rules, events); !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	p.MessagesOff = []string{TopicMorningPlan, TopicMeeting}
	if got := QuietedMessages(p, rules, events); !slices.Equal(got, []string{"напоминание о деле «Сборы» в 06:40"}) {
		t.Errorf("what is off is not hidden: %q", got)
	}
}
