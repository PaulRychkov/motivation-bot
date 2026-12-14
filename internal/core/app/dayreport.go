package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
)

const (
	dayReportBuildTimeout  = 60 * time.Second
	phoneSnapshotScanLimit = 400
)

func (a *App) dayReportMinute(p models.ChatProfile) int {
	return logic.DayReportMinute(p.DayReportMin, a.Cfg.DayReportMin)
}

func (a *App) DayReport(ctx context.Context, chatID int64, date string) (logic.DayReportView, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return logic.DayReportView{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return logic.DayReportView{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	if date == "" {
		date = a.dayAt(ctx, chatID, loc, now, now).Date
	}
	report, err := a.buildDayReport(ctx, p, loc, date, now)
	if err != nil {
		return logic.DayReportView{}, err
	}
	text := logic.RenderDayReport(report)
	return logic.DayReportView{Report: report, Text: text, Message: text.Fallback()}, nil
}

func (a *App) createDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string) error {
	report, err := a.buildDayReport(ctx, p, loc, localDate, now)
	if err != nil {
		return err
	}
	text := logic.RenderDayReport(report)
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:        models.KindDayReport,
		TriggeredBy: models.TriggerSchedule,
		Body:        text.Fallback(),
		Context: map[string]any{
			"kind_hint": "итог дня с объективной оценкой продуктивности",
			"report":    dayReportContext(report, text),
		},
	})
	if err != nil {
		return err
	}
	if iv != nil {
		a.Log.Info("отчёт о дне создан",
			zap.Int64("chat_id", p.ChatID), zap.String("date", localDate), zap.Float64("score", report.Score),
			zap.Int("productive_min", report.ProductiveMinutes), zap.Int("distraction_min", report.DistractionMinutes),
			zap.Int("unknown_min", report.UnknownMinutes))
	}
	return nil
}

func (a *App) buildDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (logic.DayReport, error) {
	reportMin := a.dayReportMinute(p)
	from, err := logic.MinuteOfLocalDay(loc, date, logic.DayReportStartMinute(p.MorningPlanMin, reportMin))
	if err != nil {
		return logic.DayReport{}, err
	}
	span, err := a.daySpan(ctx, p.ChatID, loc, date, now)
	if err != nil {
		return logic.DayReport{}, err
	}
	to := span.To.UTC()
	if now.Before(to) {
		to = now
	}
	if !to.After(from) {
		from = span.From.UTC()
	}
	ctx, cancel := context.WithTimeout(ctx, dayReportBuildTimeout)
	defer cancel()

	in := logic.DayReportInput{
		Date:          date,
		Location:      loc,
		From:          from,
		To:            to,
		TargetMinutes: a.Cfg.DayReportTargetMin,
	}
	if occs, err := a.Tasks.Occurrences(ctx, date, date, ""); err == nil {
		in.Tasks = logic.BuildDayTasks(occs)
		in.TasksOK = true
		byID, planOccs := occurrencePlan(occs)
		day := a.eventDay(ctx, p, loc, now, date, byID, planOccs)
		in.Events = &day
	} else {
		in.TasksErr = serviceReason(err)
		a.Log.Warn("отчёт о дне: задачи недоступны", zap.Error(err))
	}
	if span.Has(now) {
		in.Pomodoro = a.pomodoroSummary(ctx)
	}
	if sessions, err := a.sessions(ctx, from, to); err == nil {
		in.Sessions = focusSessions(sessions, now)
		in.SessionsOK = true
	} else {
		in.SessionsErr = serviceReason(err)
		a.Log.Warn("отчёт о дне: сессии помидора недоступны", zap.Error(err))
	}
	if raw, err := a.PomoReport.LaptopReport(ctx, date, loc.String()); err == nil {
		if rep, perr := logic.ParseLaptopReport(raw, loc); perr == nil {
			in.Laptop = &rep
		} else {
			a.Log.Warn("отчёт о дне: отчёт активности ноутбука не разобран", zap.Error(perr))
		}
	} else {
		in.LaptopErr = serviceReason(err)
		a.Log.Warn("отчёт о дне: активность ноутбука недоступна", zap.Error(err))
	}
	if timeline, err := a.phoneTimeline(ctx, p.ChatID, from, to, loc); err == nil {
		in.Phone = &timeline
	} else {
		a.Log.Warn("отчёт о дне: таймлайн телефона недоступен", zap.Error(err))
	}
	in.PhoneSummary = a.phoneDaySummary(ctx, p.ChatID, date, to, loc)
	if health, err := a.healthSessions(ctx, p.ChatID, from.Add(-logic.HealthLookback), to); err == nil {
		in.Health = health
		in.HealthOK = true
	} else {
		a.Log.Warn("отчёт о дне: сон и тренировки недоступны", zap.Error(err))
	}
	in.PhoneLastSeen = a.lastDeviceEvent(ctx, p.ChatID, nil)
	in.BandLastSeen = a.lastDeviceEvent(ctx, p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout})
	in.PhoneApp = a.phoneAppState(ctx, p.ChatID)
	in.PhoneAppSilent = a.phoneAppSilent()
	report := logic.BuildDayReport(in)
	if missing := report.Missing(); len(missing) > 0 {
		a.Log.Warn("отчёт о дне: нет части данных", zap.Int64("chat_id", p.ChatID), zap.String("date", date), zap.Any("missing", missing))
	}
	return report, nil
}

// lastDeviceEvent is when the phone last delivered an event of the kinds (any kind when nil) for
// the chat, or nil when it never did or the lookup failed.
func (a *App) lastDeviceEvent(ctx context.Context, chatID int64, kinds []string) *time.Time {
	q := a.DB.WithContext(ctx).Model(&models.DeviceEvent{}).Where("chat_id = ?", chatID)
	if len(kinds) > 0 {
		q = q.Where("kind IN ?", kinds)
	}
	var ev models.DeviceEvent
	if err := q.Order("created_at DESC").Limit(1).Find(&ev).Error; err != nil || ev.CreatedAt.IsZero() {
		return nil
	}
	at := ev.CreatedAt.UTC()
	return &at
}

var statusCode = regexp.MustCompile(`\b([45]\d\d)\b`)

// serviceReason turns a client error into a few words for the report: the HTTP status, or that the
// service did not answer at all.
func serviceReason(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "Timeout"):
		return "не ответил вовремя"
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host") || strings.Contains(msg, "dial tcp"):
		return "не отвечает"
	}
	if m := statusCode.FindStringSubmatch(msg); m != nil {
		return "отвечает " + m[1]
	}
	return "ошибка запроса"
}

// occurrencePlan turns occurrences with the task embedded into the task index and occurrence list
// that the event plan is built from.
func occurrencePlan(occs []map[string]any) (map[string]map[string]any, []map[string]any) {
	byID := make(map[string]map[string]any, len(occs))
	out := make([]map[string]any, 0, len(occs))
	for _, occ := range occs {
		task, _ := occ["task"].(map[string]any)
		if task == nil {
			continue
		}
		id, _ := occ["task_id"].(string)
		if id == "" {
			id, _ = task["id"].(string)
		}
		if id == "" {
			continue
		}
		byID[id] = task
		out = append(out, map[string]any{"task_id": id, "status": occ["status"]})
	}
	return byID, out
}

func (a *App) phoneDaySummary(ctx context.Context, chatID int64, date string, until time.Time, loc *time.Location) *logic.PhoneDaySummary {
	dayStart, dayEnd, err := logic.LocalDayBoundsUTC(loc, date)
	if err != nil {
		return nil
	}
	var evs []models.InboxEvent
	if err := a.DB.WithContext(ctx).
		Where("source = ? AND type = ? AND occurred_at >= ? AND occurred_at < ?",
			models.SourcePhone, models.TypePhoneUsageSnapshot, dayStart.Add(-time.Hour).UTC(), dayEnd.Add(time.Hour).UTC()).
		Order("occurred_at DESC").Limit(phoneSnapshotScanLimit).
		Find(&evs).Error; err != nil {
		a.Log.Warn("отчёт о дне: сводки телефона недоступны", zap.Error(err))
		return nil
	}
	var inside, after *logic.PhoneDaySummary
	for _, ev := range evs {
		occurred := ev.OccurredAt.UTC()
		if logic.LocalDate(occurred, loc) != date {
			continue
		}
		payload, ok := decodePhonePayload(ev.Payload)
		if !ok || (payload.ChatID != 0 && payload.ChatID != chatID) || (payload.Today.Date != "" && payload.Today.Date != date) {
			continue
		}
		switch {
		case !occurred.After(until):
			if inside == nil || occurred.After(inside.At) {
				inside = phoneSummaryFromPayload(payload, occurred)
			}
		case after == nil || occurred.Before(after.At):
			after = phoneSummaryFromPayload(payload, occurred)
		}
	}
	if inside != nil {
		return inside
	}
	return after
}

func decodePhonePayload(raw []byte) (phonePayload, bool) {
	data := json.RawMessage(raw)
	var env cloudevents.Envelope
	if json.Unmarshal(raw, &env) == nil && len(env.Data) > 0 {
		data = env.Data
	}
	var payload phonePayload
	if json.Unmarshal(data, &payload) != nil {
		return phonePayload{}, false
	}
	return payload, true
}

func phoneSummaryFromPayload(payload phonePayload, at time.Time) *logic.PhoneDaySummary {
	s := &logic.PhoneDaySummary{
		At:                at,
		ForegroundSeconds: int(payload.Today.TotalForegroundSeconds),
		Unlocks:           payload.Today.Unlocks,
		Apps:              []logic.PhoneAppTotal{},
	}
	for _, app := range payload.Today.Apps {
		if app.ForegroundSeconds <= 0 {
			continue
		}
		s.Apps = append(s.Apps, logic.PhoneAppTotal{
			Package: app.Package, Label: app.Label, Category: app.Category, Seconds: int(app.ForegroundSeconds),
		})
	}
	return s
}

func focusSessions(sessions []pomoclient.Session, now time.Time) []logic.FocusSession {
	out := make([]logic.FocusSession, 0, len(sessions))
	for _, s := range sessions {
		if fs, ok := logic.FocusSessionSpan(s.Kind, s.Title(), s.StartedAt, s.EndedAt, s.PausedTotalSeconds, s.FocusSeconds, now); ok {
			out = append(out, fs)
		}
	}
	return out
}

func dayReportContext(r logic.DayReport, t logic.DayReportText) map[string]any {
	youtube := r.YouTube
	if len(youtube) > 8 {
		youtube = youtube[:8]
	}
	return map[string]any{
		"title":            t.Title,
		"justification":    t.Justification,
		"facts_text":       t.Facts,
		"insights_text":    t.Insights,
		"score":            r.Score,
		"score_parts":      r.ScoreParts,
		"missing":          r.Missing(),
		"preliminary":      r.Preliminary,
		"coverage_percent": r.CoveragePercent,
		"metrics": map[string]any{
			"window":                      r.From + "–" + r.To,
			"window_minutes":              r.WindowMinutes,
			"target_productive_minutes":   r.TargetMinutes,
			"productive_minutes":          r.ProductiveMinutes,
			"unplaced_productive_minutes": r.UnplacedProductive,
			"unplaced_phone_minutes":      r.UnplacedPhone,
			"phone_measured":              r.PhoneMeasured,
			"phone_summary_at":            r.PhoneSummaryAt,
			"laptop_by_hours":             r.LaptopByHours,
			"distraction_minutes":         r.DistractionMinutes,
			"sport_minutes":               r.SportMinutes,
			"events":                      r.Events,
			"neutral_minutes":             r.NeutralMinutes,
			"unknown_minutes":             r.UnknownMinutes,
			"longest_focus":               r.LongestFocus,
			"pickups":                     r.Pickups,
			"phone_screen_minutes":        r.PhoneScreenMinutes,
			"plan":                        r.Plan,
			"top_distractions":            r.TopDistractions,
			"youtube":                     youtube,
		},
	}
}
