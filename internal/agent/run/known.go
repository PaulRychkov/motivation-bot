package run

import (
	"context"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type knowledge struct {
	text  string
	at    time.Time
	told  time.Time
	day   string
	hours hours

	bandUntil, phoneUntil *time.Time
}

const dataBehind = time.Hour

var (
	aboutBand  = regexp.MustCompile(`(?i)браслет|mi fitness`)
	aboutPhone = regexp.MustCompile(`(?i)focus|телефон`)
	saysAbsent = regexp.MustCompile(`(?i)(?:^|[^\p{L}])нет(?:$|[^\p{L}])|(?:^|[^\p{L}])не (?:переда|присыла|прислал|приш|приход|дош|доход|запис|видно|видел|знаю|известн)|неизвестн|молчит|только (?:до|по) \d`)
)

func (k knowledge) awaited(answer string) string {
	if !saysAbsent.MatchString(answer) {
		return ""
	}
	behind := func(until *time.Time) bool { return until != nil && k.told.Sub(*until) > dataBehind }
	switch {
	case aboutBand.MatchString(answer) && behind(k.bandUntil):
		return models.AwaitsBand
	case aboutPhone.MatchString(answer) && behind(k.phoneUntil):
		return models.AwaitsPhone
	}
	return ""
}

func (s *Service) knownNow(ctx context.Context, a *attempt, told time.Time) knowledge {
	data := s.dayData(ctx, a.chatID)
	out := knowledge{bandUntil: data.day.BandUntil, phoneUntil: data.day.PhoneUntil, told: told, day: livedOn(data.day, told), hours: s.hoursIn(a.profile.Timezone, data.day)}
	out.at = out.hours.now()
	out.text = strings.Join([]string{
		dateContext(out.at, livedOn(data.day, out.at)) + toldContext(told, out.at, out.day),
		renderDay(data.day, data.dayErr == nil), renderJournal(data.journal, data.jourErr),
		s.bodyContext(ctx, out.hours), s.foodContext(ctx, a.chatID, out.hours),
	}, "")
	return out
}

func (s *Service) bodyContext(ctx context.Context, at hours) string {
	if s.TasksBase == "" {
		return ""
	}
	return tools.NewWellness(s.TasksBase, at.now, at.today).Context(ctx)
}

func (s *Service) foodContext(ctx context.Context, chatID int64, at hours) string {
	if s.TasksBase == "" {
		return ""
	}
	days := []string{at.today().Format(isoDay)}
	last, found, err := s.Core.OpenEstimate(ctx, chatID, "")
	if err != nil {
		s.Log.Warn("последняя запись о еде недоступна", zap.Error(err))
	}
	if found && last.Date != days[0] {
		days = append([]string{last.Date}, days...)
	}
	w := tools.NewWellness(s.TasksBase, at.now, at.today)
	var b strings.Builder
	b.WriteString("\n## Записанная еда\n")
	for _, day := range days {
		text, err := w.DayMeals(ctx, day)
		if err != nil {
			s.Log.Warn("еда за день недоступна", zap.String("day", day), zap.Error(err))
			continue
		}
		b.WriteString(strings.TrimSpace(text) + "\n")
	}
	return b.String()
}
