package app

import (
	"context"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (a *App) messageRules(p models.ChatProfile) logic.MessageRules {
	return logic.MessageRules{
		DayReport:         a.Cfg.DayReportEnabled,
		DayReportMin:      a.dayReportMinute(p),
		MeetingLeadMin:    positiveOr(a.Cfg.MeetingLeadMin, 15),
		MeetingSilenceMin: positiveOr(a.Cfg.MeetingSilenceMin, 7),
		MeetingMaxMin:     positiveOr(a.Cfg.MeetingMaxDurMin, 240),
		EventRepeatMin:    positiveOr(a.Cfg.EventStartRepeatMin, 10),
		EventMaxAsks:      positiveOr(a.Cfg.EventStartMaxAsks, 6),
		StallGapMin:       positiveOr(a.Cfg.StallGapMin, 120),
		NudgeGapMin:       positiveOr(a.Cfg.StallCooldownMin, 150),
		LaptopRestMin:     positiveOr(a.Cfg.LaptopRestNudgeMin, 20),
		RestFromMin:       a.Cfg.PhoneRestStartMin,
		RestUntilMin:      a.Cfg.PhoneRestEndMin,
		PhoneSilentMin:    int(a.phoneAppSilent() / time.Minute),
	}
}

func (a *App) BotMessages(ctx context.Context, chatID int64) (models.BotMessages, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.BotMessages{}, err
	}
	loc := a.location(p)
	now := time.Now().UTC()
	localDate := logic.LocalDate(now, loc)
	out := models.BotMessages{Kinds: logic.BotMessageKinds(p, a.messageRules(p))}
	switch {
	case logic.Muted(p.MutedUntil, now):
		out.SilentNow = "молчит по его просьбе до " + p.MutedUntil.In(loc).Format("15:04")
	default:
		out.SilentNow = silenceReason(p, localDate, logic.LocalMinutes(now, loc))
	}
	if out.Once, err = a.onceTimes(ctx, chatID, localDate); err != nil {
		return models.BotMessages{}, err
	}
	list, err := a.snoozes(ctx, chatID, localDate)
	if err != nil {
		return models.BotMessages{}, err
	}
	for _, s := range list {
		if now.Before(s.Until) {
			out.Snoozed = append(out.Snoozed, s)
		}
	}
	return out, nil
}
