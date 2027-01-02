package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
)

const (
	journalMaxDays    = 31
	journalLastDays   = 300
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
	if q.Last > 0 {
		return a.lastJournal(ctx, p, loc, q, now), nil
	}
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
	entries, missing := a.journalOf(ctx, p, loc, q, from, to, now)
	return a.journalText(ctx, p, loc, entries, missing, from, to), nil
}

func (a *App) journalText(ctx context.Context, p models.ChatProfile, loc *time.Location, entries []models.JournalEntry, missing []string, from, to time.Time) models.Journal {
	return models.Journal{
		From: from.In(loc), To: to.In(loc), Timezone: p.Timezone,
		Entries: entries, Text: logic.JournalText(entries, a.wokeUp(ctx, p.ChatID, from, to, loc), loc), Missing: missing,
	}
}

func (a *App) wokeUp(ctx context.Context, chatID int64, from, to time.Time, loc *time.Location) map[string]time.Time {
	var kept []models.DayStart
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND date >= ? AND date <= ? AND source = ?",
		chatID, logic.LocalDate(from, loc), logic.LocalDate(to, loc), logic.DayStartSleep).Find(&kept).Error; err != nil {
		a.Log.Warn("журнал: границы дней", zap.Error(err))
	}
	out := make(map[string]time.Time, len(kept))
	for _, d := range kept {
		out[d.Date] = d.StartsAt
	}
	return out
}

func (a *App) lastJournal(ctx context.Context, p models.ChatProfile, loc *time.Location, q models.JournalQuery, now time.Time) models.Journal {
	to := now
	if !q.To.IsZero() && q.To.Before(now) {
		to = q.To
	}
	var entries []models.JournalEntry
	var missing []string
	from, until := to, to
	for days := 1; days < journalLastDays && len(entries) < q.Last && ctx.Err() == nil; days *= 2 {
		until, from = from, from.AddDate(0, 0, -min(days, journalMaxDays))
		if !q.From.IsZero() && from.Before(q.From) {
			from = q.From
		}
		if !until.After(from) {
			break
		}
		found, lacks := a.journalOf(ctx, p, loc, q, from, until, now)
		entries = append(slices.DeleteFunc(found, func(e models.JournalEntry) bool {
			return e.End != nil && e.End.After(until) && until.Before(to)
		}), entries...)
		for _, lack := range lacks {
			if !slices.Contains(missing, lack) {
				missing = append(missing, lack)
			}
		}
	}
	return a.journalText(ctx, p, loc, entries[max(0, len(entries)-q.Last):], missing, from, to)
}

func (a *App) journalOf(ctx context.Context, p models.ChatProfile, loc *time.Location, q models.JournalQuery, from, to, now time.Time) ([]models.JournalEntry, []string) {
	entries, missing := a.journal(ctx, p, loc, q.Kinds, from, to, now)
	entries = logic.JournalOf(entries, q.Kinds)
	if q.LeastMinutes > 0 {
		entries = logic.JournalLongerThan(entries, time.Duration(q.LeastMinutes)*time.Minute)
	}
	return entries, missing
}

func (a *App) journal(ctx context.Context, p models.ChatProfile, loc *time.Location, kinds []string, from, to, now time.Time) ([]models.JournalEntry, []string) {
	in := logic.JournalInput{From: from, To: to, Now: now}
	var missing []string
	lack := func(what string, err error) {
		missing = append(missing, what+": "+serviceReason(err))
		a.Log.Warn("журнал: "+what, zap.Error(err))
	}
	wanted := func(any ...string) bool {
		return len(kinds) == 0 || slices.ContainsFunc(any, func(kind string) bool { return slices.Contains(kinds, kind) })
	}
	if wanted(logic.JournalSleep, logic.JournalWorkout) {
		health, err := a.healthSessions(ctx, p.ChatID, from.Add(-logic.HealthLookback), to)
		if err != nil {
			lack("сон и тренировки", err)
		}
		in.Health = health
	}
	events, laptop := wanted(logic.JournalEvent), wanted(logic.JournalLaptop)
	if events || laptop {
		for _, date := range datesBetween(from, to, loc) {
			if events {
				a.journalEvents(ctx, p, loc, date, now, &in, lack)
			}
			if !laptop {
				continue
			}
			until := a.journalLaptop(ctx, loc, date, &in, lack)
			if silence := logic.LaptopSilence(until, now, loc); silence != "" && date == logic.LocalDate(now, loc) && until.Before(to) {
				missing = append(missing, "ноутбук: "+silence)
			}
		}
	}
	if wanted(logic.JournalPhone, logic.JournalMedia) {
		if phone, err := a.phoneTimeline(ctx, p.ChatID, from, to, loc); err == nil {
			in.Phone, in.Media = phone.Apps, phone.Media
		} else {
			lack("телефон", err)
		}
	}
	if wanted(logic.JournalPomodoro) {
		if sessions, err := a.sessions(ctx, from, to); err == nil {
			for _, s := range sessions {
				in.Sessions = append(in.Sessions, journalSession(s))
			}
		} else {
			lack("помидоры", err)
		}
	}
	if wanted(logic.JournalMessage) {
		in.Extra = append(in.Extra, a.journalMessages(ctx, p, from, to)...)
	}
	if wanted(logic.JournalTask) {
		in.Extra = append(in.Extra, a.journalTasks(ctx, p.ChatID, from, to, loc)...)
	}
	entries := logic.BuildJournal(in)
	if wanted(logic.JournalWorkout, logic.JournalMeal, logic.JournalBody) {
		entries = a.journalRecords(ctx, loc, from, to, entries)
	}
	return entries, missing
}

func datesBetween(from, to time.Time, loc *time.Location) []string {
	local := from.In(loc)
	var out []string
	for d := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc); !d.After(to); d = d.AddDate(0, 0, 1) {
		out = append(out, logic.LocalDate(d, loc))
	}
	return out
}

func (a *App) journalEvents(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, in *logic.JournalInput, lack func(string, error)) {
	occs, err := a.Tasks.Occurrences(ctx, date, date, "")
	if err != nil {
		lack("события дня "+date, err)
		return
	}
	byID, planOccs := occurrencePlan(occs)
	in.Phases = append(in.Phases, a.eventDay(ctx, p, loc, now, date, byID, planOccs).Phases...)
}

func (a *App) journalLaptop(ctx context.Context, loc *time.Location, date string, in *logic.JournalInput, lack func(string, error)) *time.Time {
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

const closedByBot = "Бот сам отметил сделанным по тренировке, не он"

func markTitle(changes changedDays, own []string, eventType string, payload map[string]any) string {
	if id, _ := payload["occurrence_id"].(string); eventType == "occurrence.completed" && slices.Contains(own, id) {
		return closedByBot
	}
	return changes.title(eventType, payload)
}

func aboutOtherDay(payload map[string]any, at time.Time, loc *time.Location) string {
	date, _ := payload["date"].(string)
	day, err := time.Parse(time.DateOnly, date)
	if err != nil || date == logic.LocalDate(at, loc) {
		return ""
	}
	return " (за " + day.Format("02.01") + ", а не за день отметки)"
}

func (a *App) journalTasks(ctx context.Context, chatID int64, from, to time.Time, loc *time.Location) []models.JournalEntry {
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
	changes, own := a.changedDaysFor(ctx, events), a.closedByTraining(ctx, chatID)
	out := make([]models.JournalEntry, 0, len(events))
	for _, ev := range events {
		var payload map[string]any
		if json.Unmarshal(ev.Payload, &payload) != nil {
			continue
		}
		title, _ := payload["title"].(string)
		if title == "" {
			continue
		}
		out = append(out, models.JournalEntry{Kind: logic.JournalTask, At: ev.OccurredAt, Title: markTitle(changes, own, ev.Type, payload) + ": " + title + aboutOtherDay(payload, ev.OccurredAt, loc), Source: "задачи"})
	}
	return out
}
