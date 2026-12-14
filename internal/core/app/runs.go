package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const (
	stepTextLimit  = 20000
	runsPageLimit  = 200
	abandonedAfter = 15 * time.Minute
)

func (a *App) publish(ev models.ChatEvent) {
	if a.Prod == nil {
		return
	}
	b, err := json.Marshal(ev)
	if err != nil {
		a.Log.Warn("marshal chat event", zap.Error(err))
		return
	}
	if err := a.Prod.Send(kafkax.TopicChatEvents, fmt.Sprint(ev.ChatID), b); err != nil {
		a.Log.Warn("событие чата не опубликовано", zap.Error(err))
	}
}

func (a *App) StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error) {
	if !models.KnownThread(run.Thread) || run.ChatID == 0 || run.Kind == "" || run.Title == "" {
		return run, fmt.Errorf("%w: прогону нужны chat_id, thread, kind и title", models.ErrInvalid)
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	run.Status, run.Steps = models.RunRunning, nil
	if err := a.DB.WithContext(ctx).Omit("Steps").Create(&run).Error; err != nil {
		return run, fmt.Errorf("create run: %w", err)
	}
	a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: run.ChatID, Run: &run})
	return run, nil
}

func clipText(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	if utf8.RuneCountInString(s) <= stepTextLimit {
		return s
	}
	return string([]rune(s)[:stepTextLimit]) + "…"
}

func (a *App) AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) (models.AgentStep, error) {
	step.ID, step.RunID = uuid.New(), runID
	step.Input, step.Output, step.Thinking, step.Error = clipText(step.Input), clipText(step.Output), clipText(step.Thinking), clipText(step.Error)
	if step.StartedAt.IsZero() {
		step.StartedAt = time.Now().UTC()
	}
	var run models.AgentRun
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", runID).First(&run).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var last struct{ Seq int }
		if err := tx.Model(&models.AgentStep{}).Select("COALESCE(MAX(seq), 0) AS seq").Where("run_id = ?", runID).Scan(&last).Error; err != nil {
			return err
		}
		step.Seq = last.Seq + 1
		if err := tx.Create(&step).Error; err != nil {
			return err
		}
		run.PromptTokens += step.PromptTokens
		run.CompletionTokens += step.CompletionTokens
		run.CachedTokens += step.CachedTokens
		run.CostUSD += step.CostUSD
		switch step.Kind {
		case models.StepModel:
			run.ModelCalls++
			run.Model = step.Name
		case models.StepTool, models.StepSkill:
			run.ToolCalls++
		}
		return tx.Model(&models.AgentRun{}).Where("id = ?", runID).Updates(map[string]any{
			"prompt_tokens": run.PromptTokens, "completion_tokens": run.CompletionTokens, "cached_tokens": run.CachedTokens,
			"cost_usd": run.CostUSD, "model_calls": run.ModelCalls, "tool_calls": run.ToolCalls, "model": run.Model,
		}).Error
	})
	if err != nil {
		return step, fmt.Errorf("шаг прогона: %w", err)
	}
	run.Steps = nil
	a.publish(models.ChatEvent{Type: models.ChatEventStep, ChatID: run.ChatID, Run: &run, Step: &step})
	return step, nil
}

func (a *App) FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) (models.AgentRun, error) {
	switch in.Status {
	case models.RunDone, models.RunSkipped, models.RunFailed:
	default:
		return models.AgentRun{}, fmt.Errorf("%w: статус прогона %q", models.ErrInvalid, in.Status)
	}
	now := time.Now().UTC()
	res := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Where("id = ?", runID).
		Updates(map[string]any{"status": in.Status, "result": clipText(in.Result), "finished_at": now})
	if res.Error != nil {
		return models.AgentRun{}, fmt.Errorf("finish run: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return models.AgentRun{}, ErrNotFound
	}
	var run models.AgentRun
	if err := a.DB.WithContext(ctx).Where("id = ?", runID).First(&run).Error; err != nil {
		return run, err
	}
	a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: run.ChatID, Run: &run})
	return run, nil
}

func (a *App) Runs(ctx context.Context, q models.RunQuery) ([]models.AgentRun, error) {
	if q.Limit <= 0 || q.Limit > runsPageLimit {
		q.Limit = 50
	}
	db := a.DB.WithContext(ctx).Where("chat_id = ?", q.ChatID)
	if q.Thread != "" {
		db = db.Where("thread = ?", q.Thread)
	}
	if !q.Before.IsZero() {
		db = db.Where("started_at < ?", q.Before.UTC())
	}
	var runs []models.AgentRun
	err := db.Preload("Steps", func(tx *gorm.DB) *gorm.DB { return tx.Order("seq") }).
		Order("started_at DESC").Limit(q.Limit).Find(&runs).Error
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
	return runs, nil
}

func (a *App) ThreadList(ctx context.Context, chatID int64) ([]models.ThreadSummary, error) {
	type row struct {
		Thread string
		Runs   int
		models.Tokens
	}
	var rows []row
	err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).
		Select("thread, COUNT(*) AS runs, SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens, SUM(cached_tokens) AS cached_tokens, SUM(cost_usd) AS cost_usd").
		Where("chat_id = ? AND started_at >= ?", chatID, time.Now().UTC().AddDate(0, 0, -30)).
		Group("thread").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	byThread := map[string]row{}
	for _, r := range rows {
		byThread[r.Thread] = r
	}
	out := make([]models.ThreadSummary, 0, len(models.Threads))
	for _, t := range models.Threads {
		s := models.ThreadSummary{Thread: t, Runs: byThread[t.ID].Runs, Tokens: byThread[t.ID].Tokens}
		var last models.AgentRun
		if err := a.DB.WithContext(ctx).Select("started_at").Where("chat_id = ? AND thread = ?", chatID, t.ID).
			Order("started_at DESC").Limit(1).Find(&last).Error; err == nil && !last.StartedAt.IsZero() {
			at := last.StartedAt
			s.LastAt = &at
		}
		out = append(out, s)
	}
	return out, nil
}

func (a *App) Usage(ctx context.Context, chatID int64) (models.UsageSummary, error) {
	var out models.UsageSummary
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return out, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	out.Month.Since = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	out.Today.Since, _, _ = logic.LocalDayBoundsUTC(loc, now.Format("2006-01-02"))
	sum := "COALESCE(SUM(model_calls), 0) AS model_calls, COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens, COALESCE(SUM(completion_tokens), 0) AS completion_tokens, COALESCE(SUM(cached_tokens), 0) AS cached_tokens, COALESCE(SUM(cost_usd), 0) AS cost_usd"
	for _, period := range []*models.UsagePeriod{&out.Today, &out.Month} {
		since := period.Since
		if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Select(sum).
			Where("chat_id = ? AND started_at >= ?", chatID, since.UTC()).Scan(period).Error; err != nil {
			return out, fmt.Errorf("usage: %w", err)
		}
		period.Since = since
	}
	out.Models = []models.UsageByModel{}
	if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Select("model, "+sum).
		Where("chat_id = ? AND started_at >= ? AND model <> ''", chatID, out.Month.Since.UTC()).
		Group("model").Order("cost_usd DESC").Scan(&out.Models).Error; err != nil {
		return out, fmt.Errorf("usage by model: %w", err)
	}
	return out, nil
}

func (a *App) record(ctx context.Context, chatID int64, thread, kind, title, status, result string, steps ...models.AgentStep) {
	run, err := a.StartRun(ctx, models.AgentRun{ChatID: chatID, Thread: thread, Kind: kind, Title: title})
	if err != nil {
		a.Log.Warn("запись фонового шага", zap.String("kind", kind), zap.Error(err))
		return
	}
	for _, s := range steps {
		if _, err := a.AddStep(ctx, run.ID, s); err != nil {
			a.Log.Warn("запись фонового шага", zap.String("kind", kind), zap.Error(err))
		}
	}
	if _, err := a.FinishRun(ctx, run.ID, models.RunFinish{Status: status, Result: result}); err != nil {
		a.Log.Warn("запись фонового шага", zap.String("kind", kind), zap.Error(err))
	}
}

func logStep(name, output string) models.AgentStep {
	return models.AgentStep{Kind: models.StepLog, Name: name, Output: output}
}

func (a *App) recordOnChange(ctx context.Context, chatID int64, thread, kind, title, status, result string, steps ...models.AgentStep) {
	key := fmt.Sprintf("%d:%s:%s", chatID, thread, kind)
	mark := status + "|" + result
	a.traceMu.Lock()
	same := a.lastTrace[key] == mark
	a.lastTrace[key] = mark
	a.traceMu.Unlock()
	if same {
		return
	}
	a.record(ctx, chatID, thread, kind, title, status, result, steps...)
}

func (a *App) closeAbandonedRuns(ctx context.Context) {
	now := time.Now().UTC()
	if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).
		Where("status = ? AND started_at < ?", models.RunRunning, now.Add(-abandonedAfter)).
		Updates(map[string]any{"status": models.RunFailed, "result": "прервано перезапуском", "finished_at": now}).Error; err != nil {
		a.Log.Warn("закрытие прерванных прогонов", zap.Error(err))
	}
}
