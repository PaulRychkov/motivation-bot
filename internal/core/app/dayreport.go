package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	dayReportBuildTimeout  = 60 * time.Second
	phoneSnapshotScanLimit = 400
	reportHistoryDays      = 6
	longestStreakDays      = 400
	lastWorkoutLookback    = 30 * 24 * time.Hour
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
	view := logic.DayReportView{Report: report, Message: logic.RenderDayReport(report)}
	if sent, ok := a.sentDayReport(ctx, p, date); ok {
		compared := logic.CompareSent(sent.CreatedAt.In(loc).Format("02.01 в 15:04"), sent.Text(), view.Message)
		view.Sent = &compared
	}
	return view, nil
}

func (a *App) createDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localDate string) error {
	seen, seenErr := a.lateDataStamp(ctx, p, loc, localDate, now)
	report, err := a.buildDayReport(ctx, p, loc, localDate, now)
	if err != nil {
		return err
	}
	text := logic.RenderDayReport(report)
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		LocalDate:   localDate,
		Kind:        models.KindDayReport,
		TriggeredBy: models.TriggerSchedule,
		Body:        text,
		Context:     map[string]any{"text": text, "day_report": report},
	})
	if err != nil {
		return err
	}
	if iv != nil && seenErr == nil {
		a.keepStamp(ctx, dayReportLateKey(p.ChatID, localDate), seen)
	}
	if iv != nil {
		a.Log.Info("отчёт о дне создан",
			zap.Int64("chat_id", p.ChatID), zap.String("date", localDate), zap.Float64p("score", report.Score),
			zap.Int("productive_min", report.ProductiveMinutes), zap.Int("distraction_min", report.DistractionMinutes),
			zap.Int("unknown_min", report.UnknownMinutes))
	}
	return nil
}

func (a *App) buildDayReport(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (logic.DayReport, error) {
	ctx, cancel := context.WithTimeout(ctx, dayReportBuildTimeout)
	defer cancel()
	in, err := a.dayReportInput(ctx, p, loc, date, now)
	if err != nil {
		return logic.DayReport{}, err
	}
	a.addEvaluations(ctx, p, loc, date, &in)
	in.History = a.daysBefore(ctx, p, loc, date, now, 1, reportHistoryDays)
	report := logic.BuildDayReport(in)
	for len(in.History) < longestStreakDays && logic.StreakContinues(report, in.History) {
		older := a.daysBefore(ctx, p, loc, date, now, len(in.History)+1, reportHistoryDays)
		if len(older) == 0 {
			break
		}
		in.History = append(in.History, older...)
		report = logic.BuildDayReport(in)
	}
	if missing := report.Missing(); len(missing) > 0 {
		a.Log.Warn("отчёт о дне: нет части данных", zap.Int64("chat_id", p.ChatID), zap.String("date", date), zap.Any("missing", missing))
	}
	return report, nil
}

func (a *App) daysBefore(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time, from, count int) []logic.DayReport {
	midnight, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return nil
	}
	out := make([]logic.DayReport, 0, count)
	for back := from; back < from+count; back++ {
		in, err := a.dayReportInput(ctx, p, loc, midnight.AddDate(0, 0, -back).Format("2006-01-02"), now)
		if err != nil {
			a.Log.Warn("отчёт о дне: прошлый день недоступен", zap.String("date", date), zap.Int("back", back), zap.Error(err))
			break
		}
		out = append(out, logic.BuildDayReport(in))
	}
	return out
}

func (a *App) dayReportInput(ctx context.Context, p models.ChatProfile, loc *time.Location, date string, now time.Time) (logic.DayReportInput, error) {
	midnight, _, err := logic.LocalDayBoundsUTC(loc, date)
	if err != nil {
		return logic.DayReportInput{}, err
	}
	span, err := a.daySpan(ctx, p.ChatID, loc, date, now)
	if err != nil {
		return logic.DayReportInput{}, err
	}
	to := span.To.UTC()
	if now.Before(to) {
		to = now
	}
	p = a.onDay(ctx, p, date)
	in := logic.DayReportInput{
		Date:          date,
		Location:      loc,
		To:            to,
		TargetMinutes: a.Cfg.DayReportTargetMin,
		PlannedWake:   midnight.Add(time.Duration(logic.DayReportStartMinute(p.MorningPlanMin, a.dayReportMinute(p))) * time.Minute),
		PlannedEnd:    midnight.Add(time.Duration(p.EveningReviewMin) * time.Minute),
		DayOpen:       now.Before(span.To),
	}
	if health, err := a.healthSessions(ctx, p.ChatID, midnight.Add(-lastWorkoutLookback), to); err == nil {
		in.HealthOK = true
		for _, s := range health {
			if s.End.After(midnight.Add(-logic.HealthLookback)) {
				in.Health = append(in.Health, s)
			}
		}
		for _, w := range logic.Workouts(health, midnight.Add(-lastWorkoutLookback), midnight) {
			if logic.TrainingSession(w) && (in.LastWorkout == nil || w.End.After(*in.LastWorkout)) {
				in.LastWorkout = &w.End
			}
		}
	} else {
		a.Log.Warn("отчёт о дне: сон и тренировки недоступны", zap.Error(err))
	}
	in.Told = a.toldWorkouts(ctx, date)
	in.BandKnownUntil = a.bandKnownUntil(ctx, p.ChatID)
	signs := a.awake(ctx, p.ChatID, midnight)
	if raw, err := a.PomoReport.LaptopReport(ctx, date, loc.String()); err == nil {
		if rep, perr := logic.ParseLaptopReport(raw, loc); perr == nil {
			in.Laptop = &rep
		} else {
			in.LaptopErr = "отчёт не разобран"
			a.Log.Warn("отчёт о дне: отчёт активности ноутбука не разобран", zap.Error(perr))
		}
	} else {
		in.LaptopErr = serviceReason(err)
		a.Log.Warn("отчёт о дне: активность ноутбука недоступна", zap.Error(err))
	}
	in.Wake = logic.WakeTime(midnight, in.PlannedWake, logic.NightSleep(in.Health, date, loc), signs)
	in.From = in.Wake.At.UTC()
	if !to.After(in.From) {
		in.From = span.From.UTC()
	}
	from := in.From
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
	in.Study = a.studyLine(ctx, date)
	if span.Has(now) {
		pomo, err := a.pomodoroSummary(ctx, span.From, now)
		if err != nil {
			in.PomodoroErr = serviceReason(err)
			a.Log.Warn("отчёт о дне: помидоры видны не полностью", zap.Error(err))
		}
		if pomo != nil {
			pomo.Planned = plannedSlots(a.dayPlan(ctx, p.ChatID, date, pomo), in.Tasks, in.TasksOK)
		}
		in.Pomodoro = pomo
	}
	if sessions, err := a.sessions(ctx, from, to); err == nil {
		in.Sessions = focusSessions(sessions, now)
		in.SessionsOK = true
		if !span.Has(now) {
			in.Pomodoro = &models.PomodoroSummary{Credit: creditOf(sessions), Planned: plannedSlots(a.keptPlan(ctx, p.ChatID, date), in.Tasks, in.TasksOK)}
		}
	} else {
		in.SessionsErr = serviceReason(err)
		a.Log.Warn("отчёт о дне: сессии помидора недоступны", zap.Error(err))
	}
	if timeline, err := a.phoneTimeline(ctx, p.ChatID, from, to, loc); err == nil {
		in.Phone = &timeline
	} else {
		a.Log.Warn("отчёт о дне: таймлайн телефона недоступен", zap.Error(err))
	}
	in.PhoneSummary = a.phoneDaySummary(ctx, p.ChatID, date, to, loc)
	in.PhoneLastSeen = a.lastDeviceEvent(ctx, p.ChatID, nil)
	in.BandLastSeen = a.lastDeviceEvent(ctx, p.ChatID, []string{logic.PhoneSleep, logic.PhoneWorkout})
	in.PhoneApp = a.phoneAppState(ctx, p.ChatID)
	in.PhoneAppSilent = a.phoneAppSilent()
	return in, nil
}

func (a *App) studyLine(ctx context.Context, date string) *logic.StudyLine {
	if a.Study == nil {
		return nil
	}
	brief, err := a.Study.Brief(ctx, date)
	if err != nil {
		a.Log.Warn("отчёт о дне: учёба недоступна", zap.Error(err))
		return nil
	}
	return &logic.StudyLine{
		Minutes: brief.Minutes, Answers: brief.Answers, Lessons: brief.Lessons, CardsLeft: brief.Cards,
		WeekDays: brief.Week.Done, WeekGoal: brief.Week.Goal, WeekStreak: brief.Week.Streak,
	}
}

func foodLine(n tasksclient.Nutrition, date string) *logic.FoodLine {
	for _, day := range n.Days {
		if day.Date != date || day.Meals == 0 {
			continue
		}
		whole := func(v float64) int { return int(math.Round(v)) }
		goals := n.Targets.Values
		return &logic.FoodLine{
			Meals: day.Meals, Kcal: whole(day.Total["kcal"]), KcalGoal: whole(goals["kcal"]),
			Protein: whole(day.Total["protein"]), ProteinGoal: whole(goals["protein"]),
		}
	}
	return nil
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
