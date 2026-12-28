package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	trainedDaysBack   = 3
	trainedClosedKept = 100
)

var openOccurrence = map[string]bool{"pending": true, "missed": true}

func trainedClosedKey(chatID int64) string {
	return fmt.Sprintf("trained_closed:%d", chatID)
}

func (a *App) closeTrainedEvents(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any) {
	today, err := time.ParseInLocation("2006-01-02", a.dayAt(ctx, p.ChatID, loc, now, now).Date, loc)
	if err != nil {
		return
	}
	for back := 0; back <= trainedDaysBack; back++ {
		a.closeTrainedDay(ctx, p, loc, now, today.AddDate(0, 0, -back).Format("2006-01-02"), byID)
	}
}

func (a *App) closeTrainedDate(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, date string) {
	tasks, err := a.Tasks.Tasks(ctx)
	if err != nil {
		a.Log.Warn("план для отметки тренировки недоступен", zap.Error(err))
		return
	}
	byID := make(map[string]map[string]any, len(tasks))
	for _, task := range tasks {
		if id, _ := task["id"].(string); id != "" {
			byID[id] = task
		}
	}
	a.closeTrainedDay(ctx, p, loc, now, date, byID)
}

func (a *App) closeTrainedDay(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, date string, byID map[string]map[string]any) {
	how := a.trainingEvidence(ctx, p.ChatID, loc, date, now)
	if how == "" {
		return
	}
	occs, err := a.Tasks.Occurrences(ctx, date, date, "")
	if err != nil {
		a.Log.Warn("события дня с тренировкой недоступны", zap.String("date", date), zap.Error(err))
		return
	}
	closed := a.closedByTraining(ctx, p.ChatID)
	before := len(closed)
	for _, occ := range occs {
		id, _ := occ["id"].(string)
		status, _ := occ["status"].(string)
		if id == "" || !openOccurrence[status] || slices.Contains(closed, id) {
			continue
		}
		events := logic.PlanEventsFrom(byID, []map[string]any{occ}, nil)
		if len(events) != 1 || !logic.SportEvent(events[0]) {
			continue
		}
		title := "«" + events[0].Title + "» за " + texts.DateRuISO(date)
		if err := a.Tasks.Complete(ctx, id); err != nil {
			a.broke(ctx, p.ChatID, loc, models.ThreadPlan, kindEvents, "Не отметил "+title+" сделанным", err.Error())
			continue
		}
		closed = append(closed, id)
		a.record(ctx, p.ChatID, models.ThreadPlan, kindEvents, "Отметил "+title+" сделанным", models.RunDone, how)
	}
	if len(closed) == before {
		return
	}
	value, err := json.Marshal(closed[max(0, len(closed)-trainedClosedKept):])
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, trainedClosedKey(p.ChatID), value, nil); err != nil {
		a.Log.Warn("какие события закрыты по тренировке", zap.Error(err))
	}
}

func (a *App) closedByTraining(ctx context.Context, chatID int64) []string {
	var note models.AgentNote
	var closed []string
	if err := a.DB.WithContext(ctx).Where("key = ?", trainedClosedKey(chatID)).Limit(1).Find(&note).Error; err != nil {
		a.Log.Warn("какие события закрыты по тренировке", zap.Error(err))
		return nil
	}
	if len(note.Value) > 0 {
		if err := json.Unmarshal(note.Value, &closed); err != nil {
			a.Log.Warn("какие события закрыты по тренировке", zap.Error(err))
		}
	}
	return closed
}

func (a *App) trainingEvidence(ctx context.Context, chatID int64, loc *time.Location, date string, now time.Time) string {
	var told []string
	for _, w := range a.toldWorkouts(ctx, date) {
		if !w.Skipped {
			told = append(told, w.Name())
		}
	}
	if len(told) > 0 {
		return "Тренировка с твоих слов: " + strings.Join(told, "; ")
	}
	span, err := a.daySpan(ctx, chatID, loc, date, now)
	if err != nil {
		return ""
	}
	health, err := a.healthSessions(ctx, chatID, span.From.Add(-logic.HealthLookback), span.To)
	if err != nil {
		a.Log.Warn("тренировки браслета для плана", zap.Error(err))
		return ""
	}
	for _, s := range health {
		if logic.TrainingSession(s) && span.Has(s.Start) {
			return "Тренировка по браслету: " + s.Start.In(loc).Format("15:04") + "–" + s.End.In(loc).Format("15:04")
		}
	}
	return ""
}
