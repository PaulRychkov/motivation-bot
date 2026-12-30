package logic

import (
	"fmt"
	"slices"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	MomentMaxMin = 5
	minutesInDay = 24 * 60
)

type MessageRules struct {
	DayReport         bool
	DayReportMin      int
	MeetingLeadMin    int
	MeetingSilenceMin int
	MeetingMaxMin     int
	EventRepeatMin    int
	EventMaxAsks      int
	StallGapMin       int
	NudgeGapMin       int
	LaptopRestMin     int
	RestFromMin       int
	RestUntilMin      int
	PhoneSilentMin    int
}

func BotMessageKinds(p models.ChatProfile, r MessageRules) []models.BotMessageKind {
	clock := func(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }
	quietRest := ""
	if r.RestFromMin != r.RestUntilMin {
		quietRest = fmt.Sprintf("; с %s до %s не пишет", clock(r.RestFromMin), clock(r.RestUntilMin))
	}
	when := map[string]string{
		TopicMorningPlan:   "каждый день в " + clock(p.MorningPlanMin) + ", но ждёт, пока он проснётся и будет за ноутбуком или телефоном",
		TopicEveningReview: "каждый день в " + clock(p.EveningReviewMin),
		TopicDayReport:     "каждый день в " + clock(r.DayReportMin) + ", с оценкой дня",
		TopicPraise:        "когда задача отмечена сделанной, раз в день на задачу",
		TopicDeadline:      "когда срок задачи сегодня или завтра, один раз на срок",
		TopicMeeting: fmt.Sprintf("за %d мин до дела со временем не длиннее %d мин; у дела с помидорами ещё в начале и через %d мин, если помидор не запущен; дело без помидоров не длиннее %d мин — напоминание, приходит в своё время",
			r.MeetingLeadMin, r.MeetingMaxMin, r.MeetingSilenceMin, MomentMaxMin),
		TopicEventQuestion: fmt.Sprintf("«Начал собираться?» в начале дела, где нужно подтвердить старт; без ответа повторит один раз, после «ещё нет» спрашивает каждые %d мин, всего до %d раз",
			r.EventRepeatMin, r.EventMaxAsks),
		TopicWorkoutSurvey: "после тренировки по браслету — форма с подходами",
		TopicPhoneApp: fmt.Sprintf("когда приложение на телефоне %d мин не выходит на связь, когда снова выходит и когда ему не хватает разрешения; в любое время, пока он не спит",
			r.PhoneSilentMin),
		TopicPhoneDistraction: "когда долго сидит в играх, соцсетях или видео и когда исчерпан дневной лимит телефона" + quietRest,
		TopicIdleNudge: fmt.Sprintf("когда дела на сегодня есть, а помидоров нет %d мин или за ноутбуком отдых %d мин, не чаще раза в %d мин%s",
			r.StallGapMin, r.LaptopRestMin, r.NudgeGapMin, quietRest),
		TopicPing: fmt.Sprintf("по своему поводу, не чаще %d раз в день", p.FreePingDailyBudget),
	}
	notSent := map[string]string{}
	if r.DayReport {
		notSent[TopicEveningReview] = "вместо вечернего итога уходит отчёт о дне"
	} else {
		notSent[TopicDayReport] = "отчёт о дне выключен на сервере"
	}
	out := make([]models.BotMessageKind, 0, len(messageTopics))
	for _, topic := range messageTopics {
		kind := models.BotMessageKind{Kind: topic, When: when[topic], Off: slices.Contains(p.MessagesOff, topic), NotSent: notSent[topic]}
		if kind.NotSent != "" {
			kind.When = ""
		}
		out = append(out, kind)
	}
	return out
}

func QuietedMessages(p models.ChatProfile, r MessageRules, tomorrow []PlanEvent) []string {
	hidden := func(minute int) bool {
		return InQuietHours(p.QuietStartMin, p.QuietEndMin, (minute+minutesInDay)%minutesInDay)
	}
	sent := func(topic string) bool { return !slices.Contains(p.MessagesOff, topic) }
	var out []string
	if sent(TopicMorningPlan) && hidden(p.MorningPlanMin) {
		out = append(out, "утренний план в "+minuteText(p.MorningPlanMin)+" — придёт только после "+minuteText(*p.QuietEndMin))
	}
	if r.DayReport && sent(TopicDayReport) && hidden(r.DayReportMin) {
		out = append(out, "отчёт о дне в "+minuteText(r.DayReportMin))
	}
	for _, e := range tomorrow {
		asked := e.ConfirmStart && sent(TopicEventQuestion) && hidden(e.StartMin)
		reminded := e.DurationMin <= r.MeetingMaxMin && sent(TopicMeeting) && hidden(e.StartMin-r.MeetingLeadMin)
		if asked || reminded {
			out = append(out, "напоминание о деле «"+e.Title+"» в "+minuteText(e.StartMin))
		}
	}
	return out
}
