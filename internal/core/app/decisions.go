package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	tallyStepName  = "tally"
	tallyStepTitle = "Итого за день"
	localDayLayout = "2006-01-02"
)

const (
	kindWorkNudge    = "work_nudge"
	kindStallNudge   = "stall_nudge"
	kindLaptopRest   = "laptop_rest"
	kindMeeting      = "meeting"
	kindEventStart   = "event_start"
	kindSilence      = "silence"
	kindHeld         = "held"
	kindWithheld     = "withheld"
	kindPhoneApp     = "phone_app"
	kindOutage       = "own_outage"
	kindPhoneAdvice  = "phone_advice"
	kindSchedule     = "schedule"
	kindReminder     = "reminder"
	kindPhoneEvents  = "phone_events"
	kindPhoneBeat    = "phone_beat"
	kindEvents       = "events"
	kindInboxDefer   = "inbox_deferred"
	kindOfflineSync  = "offline_sync"
	kindOutbox       = "outbox"
	kindResend       = "resend"
	kindRetention    = "retention"
	kindDayStart     = "day_start"
	kindReportGaps   = "report_gaps"
	kindMeal         = "meal"
	kindWorkoutSave  = "workout_save"
	kindWorkoutSync  = "workout_sync"
	kindSurvey       = "survey"
	kindBodyFigures  = "body"
	kindCorrection   = "correction"
	kindDayReportFix = "day_report_fix"
)

type tally struct {
	Label string
	Count int
}

type decision struct {
	ChatID int64
	Thread string
	Kind   string
	Title  string
	Status string
	Detail string
	Tally  []tally
	Loc    *time.Location
}

func (a *App) skipped(ctx context.Context, chatID int64, loc *time.Location, thread, kind, title string) uuid.UUID {
	return a.decide(ctx, decision{ChatID: chatID, Thread: thread, Kind: kind, Title: title, Status: models.RunSkipped, Loc: loc})
}

func (a *App) happened(ctx context.Context, chatID int64, loc *time.Location, thread, kind, title, detail string) uuid.UUID {
	return a.decide(ctx, decision{ChatID: chatID, Thread: thread, Kind: kind, Title: title, Status: models.RunDone, Detail: detail, Loc: loc})
}

func (a *App) broke(ctx context.Context, chatID int64, loc *time.Location, thread, kind, title, detail string) uuid.UUID {
	return a.decide(ctx, decision{ChatID: chatID, Thread: thread, Kind: kind, Title: title, Status: models.RunFailed, Detail: detail, Loc: loc})
}

func (a *App) everyChat(ctx context.Context, d decision) {
	var chats []int64
	if err := a.DB.WithContext(ctx).Model(&models.ChatProfile{}).Pluck("chat_id", &chats).Error; err != nil {
		a.Log.Warn("чаты для записи решения", zap.String("kind", d.Kind), zap.Error(err))
		return
	}
	for _, chat := range chats {
		d.ChatID = chat
		a.decide(ctx, d)
	}
}

func (a *App) holdBack(ctx context.Context, p models.ChatProfile, loc *time.Location, kind, subject, reason string) uuid.UUID {
	return a.skipped(ctx, p.ChatID, loc, models.ThreadWatch, kind, subject+": "+reason)
}

func silenceReason(p models.ChatProfile, localDate string, localMin int) string {
	switch {
	case logic.IsPaused(p.PausedUntil, localDate):
		return "пауза до " + texts.DateRuISO(p.PausedUntil.String())
	case logic.InQuietHours(p.QuietStartMin, p.QuietEndMin, localMin):
		return "тихие часы"
	}
	return ""
}

func (a *App) chatLocation(ctx context.Context, chatID int64) *time.Location {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return time.UTC
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

func (a *App) decide(ctx context.Context, d decision) uuid.UUID {
	if d.ChatID == 0 || d.Title == "" {
		return uuid.Nil
	}
	if d.Loc == nil {
		d.Loc = a.chatLocation(ctx, d.ChatID)
	}
	now := time.Now().UTC()
	from, to, err := logic.LocalDayBoundsUTC(d.Loc, now.In(d.Loc).Format(localDayLayout))
	if err != nil {
		a.Log.Warn("граница дня для решения", zap.String("kind", d.Kind), zap.Error(err))
		return uuid.Nil
	}
	a.decisionMu.Lock()
	defer a.decisionMu.Unlock()
	var last models.AgentRun
	err = a.DB.WithContext(ctx).
		Where("chat_id = ? AND thread = ? AND kind = ? AND title = ? AND status = ? AND started_at >= ? AND started_at < ?",
			d.ChatID, d.Thread, d.Kind, d.Title, d.Status, from, to).
		Order("started_at DESC").Limit(1).Find(&last).Error
	if err != nil {
		a.Log.Warn("поиск прошлого решения", zap.String("kind", d.Kind), zap.Error(err))
		return uuid.Nil
	}
	if last.ID != uuid.Nil {
		return a.repeatDecision(ctx, last, d, now)
	}
	return a.startDecision(ctx, d, now)
}

func (d decision) result(totals []models.Field) string {
	if len(totals) == 0 {
		return d.Detail
	}
	parts := make([]string, 0, len(totals))
	for _, f := range totals {
		parts = append(parts, f.Label+" "+f.Value)
	}
	return texts.Capitalize(strings.Join(parts, ", "))
}

func (d decision) fields() []models.Field {
	out := make([]models.Field, 0, len(d.Tally))
	for _, t := range d.Tally {
		if t.Count == 0 {
			continue
		}
		out = append(out, models.Field{Label: t.Label, Value: strconv.Itoa(t.Count)})
	}
	return out
}

func (a *App) startDecision(ctx context.Context, d decision, now time.Time) uuid.UUID {
	totals := d.fields()
	result, _ := clipText(d.result(totals))
	run := models.AgentRun{
		ID: uuid.New(), ChatID: d.ChatID, Thread: d.Thread, Kind: d.Kind, Title: d.Title, Status: d.Status, Result: result,
		StartedAt: now, FinishedAt: &now, LastAt: now, Repeats: 1,
	}
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		if len(totals) == 0 {
			return nil
		}
		step := models.AgentStep{
			RunID: run.ID, Seq: 1, Kind: models.StepLog, Name: tallyStepName, Title: tallyStepTitle, StartedAt: now,
			Request: models.PackFields(totals),
		}
		return tx.Create(&step).Error
	})
	if err != nil {
		a.Log.Warn("запись решения", zap.String("kind", d.Kind), zap.Error(err))
		return uuid.Nil
	}
	a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: run.ChatID, Run: &run})
	return run.ID
}

func (a *App) repeatDecision(ctx context.Context, last models.AgentRun, d decision, now time.Time) uuid.UUID {
	totals := d.fields()
	if len(totals) > 0 {
		totals = a.addToTally(ctx, last.ID, totals)
	}
	result, _ := clipText(d.result(totals))
	updates := map[string]any{"repeats": gorm.Expr("repeats + 1"), "last_at": now}
	if result != "" {
		updates["result"] = result
	}
	if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Where("id = ?", last.ID).Updates(updates).Error; err != nil {
		a.Log.Warn("повтор решения", zap.String("kind", d.Kind), zap.Error(err))
		return uuid.Nil
	}
	last.Repeats++
	last.LastAt = now
	if result != "" {
		last.Result = result
	}
	a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: last.ChatID, Run: &last})
	return last.ID
}

func (a *App) addToTally(ctx context.Context, runID uuid.UUID, add []models.Field) []models.Field {
	var step models.AgentStep
	if err := a.DB.WithContext(ctx).Where("run_id = ? AND name = ?", runID, tallyStepName).Limit(1).Find(&step).Error; err != nil {
		a.Log.Warn("итоги решения", zap.Error(err))
		return add
	}
	totals := models.UnpackFields(step.Request)
	for _, f := range add {
		totals = mergeField(totals, f)
	}
	if step.ID == uuid.Nil {
		created := models.AgentStep{RunID: runID, Seq: 1, Kind: models.StepLog, Name: tallyStepName, Title: tallyStepTitle, StartedAt: time.Now().UTC(), Request: models.PackFields(totals)}
		if err := a.DB.WithContext(ctx).Create(&created).Error; err != nil {
			a.Log.Warn("итоги решения", zap.Error(err))
		}
		return totals
	}
	if err := a.DB.WithContext(ctx).Model(&models.AgentStep{}).Where("id = ?", step.ID).Update("request", models.PackFields(totals)).Error; err != nil {
		a.Log.Warn("итоги решения", zap.Error(err))
	}
	return totals
}

func mergeField(totals []models.Field, add models.Field) []models.Field {
	for i, f := range totals {
		if f.Label != add.Label {
			continue
		}
		have, _ := strconv.Atoi(f.Value)
		more, _ := strconv.Atoi(add.Value)
		totals[i].Value = strconv.Itoa(have + more)
		return totals
	}
	return append(totals, add)
}
