package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
)

const (
	journalMaxDays    = 31
	journalMessageLen = 160
	journalRowLimit   = 300
)

func (a *App) Journal(ctx context.Context, chatID int64, q models.JournalQuery) (models.Journal, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.Journal{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return models.Journal{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	from, to := q.From, q.To
	if q.Date != "" || from.IsZero() {
		span := a.dayAt(ctx, chatID, loc, now, now)
		if q.Date != "" {
			if span, err = a.daySpan(ctx, chatID, loc, q.Date, now); err != nil {
				return models.Journal{}, err
			}
		}
		from, to = span.From, span.To
	}
	if to.IsZero() || to.After(now) {
		to = now
	}
	if !to.After(from) {
		return models.Journal{}, fmt.Errorf("%w: этот период ещё не наступил", models.ErrInvalid)
	}
	if to.Sub(from) > journalMaxDays*24*time.Hour {
		return models.Journal{}, fmt.Errorf("%w: период больше %d дней", models.ErrInvalid, journalMaxDays)
	}
	entries, missing := a.journal(ctx, p, loc, from, to, now)
	entries = logic.JournalOf(entries, q.Kinds)
	if q.LeastMinutes > 0 {
		entries = logic.JournalLongerThan(entries, time.Duration(q.LeastMinutes)*time.Minute)
	}
	return models.Journal{
		From: from.In(loc), To: to.In(loc), Timezone: p.Timezone,
		Entries: entries, Text: logic.JournalText(entries, loc), Missing: missing,
	}, nil
}

func (a *App) journal(ctx context.Context, p models.ChatProfile, loc *time.Location, from, to, now time.Time) ([]models.JournalEntry, []string) {
	in := logic.JournalInput{From: from, To: to, Now: now}
	var missing []string
	lack := func(what string, err error) {
		missing = append(missing, what+": "+serviceReason(err))
		a.Log.Warn("журнал: "+what, zap.Error(err))
	}
	health, err := a.healthSessions(ctx, p.ChatID, from.Add(-logic.HealthLookback), to)
	if err != nil {
		lack("сон и тренировки", err)
	}
	in.Health = health
	for _, date := range datesBetween(from, to, loc) {
		until := a.journalDay(ctx, p, loc, date, now, &in, lack)
		if silence := logic.LaptopSilence(until, now, loc); silence != "" && date == logic.LocalDate(now, loc) && until.Before(to) {
			missing = append(missing, "ноутбук: "+silence)
		}
	}
	if phone, err := a.phoneTimeline(ctx, p.ChatID, from, to, loc); err == nil {
		in.Phone, in.Media = phone.Apps, phone.Media
	} else {
		lack("телефон", err)
	}
	if sessions, err := a.sessions(ctx, from, to); err == nil {
		for _, s := range sessions {
			in.Sessions = append(in.Sessions, journalSession(s))
		}
	} else {
		lack("помидоры", err)
	}
	in.Extra = append(a.journalMessages(ctx, p, from, to), a.journalTasks(ctx, from, to)...)
	return a.journalRecords(ctx, loc, from, to, logic.BuildJournal(in)), missing
}

func datesBetween(from, to time.Time, loc *time.Location) []string {
	local := from.In(loc)
	var out []string
	for d := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc); !d.After(to); d = d.AddDate(0, 0, 1) {
		out = append(out, logic.LocalDate(d, loc))
	}
	return out
}

func (a *App) journalDay(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, in *logic.JournalInput, lack func(string, error)) *time.Time {
	if occs, err := a.Tasks.Occurrences(ctx, date, date, ""); err == nil {
		byID, planOccs := occurrencePlan(occs)
		in.Phases = append(in.Phases, a.eventDay(ctx, p, loc, now, date, byID, planOccs).Phases...)
	} else {
		lack("события дня "+date, err)
	}
	raw, err := a.PomoReport.LaptopReport(ctx, date, loc.String())
	if err != nil {
		lack("ноутбук "+date, err)
		return nil
	}
	report, err := logic.ParseLaptopReport(raw, loc)
	if err != nil {
		lack("ноутбук "+date, err)
		return nil
	}
	for _, s := range report.Timeline {
		if n := len(in.Laptop); n > 0 && s.Start.Before(in.Laptop[n-1].End) {
			continue
		}
		in.Laptop = append(in.Laptop, s)
	}
	return report.Until
}

func (a *App) sessions(ctx context.Context, from, to time.Time) ([]pomoclient.Session, error) {
	lastErr := fmt.Errorf("источник помидоров не настроен")
	for _, c := range a.laptopSources() {
		sessions, err := c.Sessions(ctx, from, to)
		if err == nil {
			return sessions, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func journalSession(s pomoclient.Session) logic.JournalSession {
	out := logic.JournalSession{
		Kind: s.Kind, Title: s.Title(), Start: s.StartedAt, End: s.EndedAt,
		PlannedSeconds: s.PlannedDurationSeconds, WorkedSeconds: s.FocusSeconds,
	}
	if s.Outcome != nil {
		out.Outcome = *s.Outcome
	}
	return out
}

func (a *App) journalMessages(ctx context.Context, p models.ChatProfile, from, to time.Time) []models.JournalEntry {
	msgs, err := a.SearchDialog(ctx, p.ChatID, models.DialogQuery{From: from, To: to, Limit: journalRowLimit})
	if err != nil {
		a.Log.Warn("журнал: сообщения", zap.Error(err))
		return nil
	}
	out := make([]models.JournalEntry, 0, len(msgs))
	for _, m := range msgs {
		e := models.JournalEntry{Kind: logic.JournalMessage, At: m.CreatedAt, Title: "Павел написал", Source: "чат"}
		switch {
		case m.Role == models.RoleAssistant:
			e.Title = "Бот написал"
		case m.Origin == models.OriginButton:
			e.Title = "Павел нажал кнопку"
		case m.Origin == models.OriginForm:
			e.Title = "Павел заполнил форму"
		}
		if m.DeletedAt != nil {
			e.Title += " (удалено)"
		}
		e.Detail = "«" + logic.ShortText(m.Text(), journalMessageLen) + "»"
		out = append(out, e)
	}
	return out
}

var taskEventTitles = map[string]string{
	"occurrence.completed":   "Задача выполнена",
	"occurrence.skipped":     "Задача пропущена",
	"occurrence.rescheduled": "Задача перенесена",
	"occurrence.reopened":    "Отметка снята",
	"task.completed":         "Задача закрыта",
}

func (a *App) journalTasks(ctx context.Context, from, to time.Time) []models.JournalEntry {
	kinds := make([]string, 0, len(taskEventTitles))
	for k := range taskEventTitles {
		kinds = append(kinds, k)
	}
	var events []models.InboxEvent
	if err := a.DB.WithContext(ctx).
		Where("source = ? AND type IN ? AND occurred_at >= ? AND occurred_at < ?", models.SourceTasks, kinds, from.UTC(), to.UTC()).
		Order("occurred_at").Limit(journalRowLimit).Find(&events).Error; err != nil {
		a.Log.Warn("журнал: задачи", zap.Error(err))
		return nil
	}
	out := make([]models.JournalEntry, 0, len(events))
	for _, ev := range events {
		var payload struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(ev.Payload, &payload) != nil || payload.Title == "" {
			continue
		}
		out = append(out, models.JournalEntry{Kind: logic.JournalTask, At: ev.OccurredAt, Title: taskEventTitles[ev.Type] + ": " + payload.Title, Source: "задачи"})
	}
	return out
}
