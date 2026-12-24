package app

import (
	"cmp"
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

const (
	chatEventsQueued = 1024
	stepAttempts     = 3
)

const (
	stepModel    = "COALESCE(NULLIF(s.model, ''), s.name)"
	usageByModel = stepModel + " AS model, COUNT(*) AS model_calls, COALESCE(SUM(s.prompt_tokens), 0) AS prompt_tokens, COALESCE(SUM(s.completion_tokens), 0) AS completion_tokens, COALESCE(SUM(s.cached_tokens), 0) AS cached_tokens, COALESCE(SUM(s.reasoning_tokens), 0) AS reasoning_tokens, COALESCE(SUM(s.cost_usd), 0) AS cost_usd"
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
	out := chatEvent{key: fmt.Sprint(ev.ChatID), body: b}
	if a.chatEvents == nil {
		a.sendChatEvent(out)
		return
	}
	select {
	case a.chatEvents <- out:
	default:
		a.Log.Warn("очередь событий чата полна, событие пропущено", zap.String("type", ev.Type))
	}
}

type chatEvent struct {
	key  string
	body []byte
}

func (a *App) sendChatEvent(ev chatEvent) {
	if err := a.Prod.Send(kafkax.TopicChatEvents, ev.key, ev.body); err != nil {
		a.Log.Warn("событие чата не опубликовано", zap.Error(err))
	}
}

func (a *App) StartChatEvents(ctx context.Context) {
	a.chatEvents = make(chan chatEvent, chatEventsQueued)
	go func() {
		for {
			select {
			case ev := <-a.chatEvents:
				a.sendChatEvent(ev)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (a *App) StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error) {
	if !models.KnownThread(run.Thread) || run.ChatID == 0 || run.Kind == "" || run.Title == "" {
		return run, fmt.Errorf("%w: прогону нужны chat_id, thread, kind и title", models.ErrInvalid)
	}
	if run.ID != uuid.Nil {
		var existing models.AgentRun
		err := a.DB.WithContext(ctx).Where("id = ?", run.ID).First(&existing).Error
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return run, fmt.Errorf("find run: %w", err)
		}
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	run.Status, run.Steps, run.LastAt = models.RunRunning, nil, run.StartedAt
	if err := a.DB.WithContext(ctx).Omit("Steps").Create(&run).Error; err != nil {
		return run, fmt.Errorf("create run: %w", err)
	}
	a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: run.ChatID, Run: &run})
	return run, nil
}

func clipText(s string) (string, bool) {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	if utf8.RuneCountInString(s) <= stepTextLimit {
		return s, false
	}
	return string([]rune(s)[:stepTextLimit]) + "…", true
}

func clipStep(step *models.AgentStep) {
	for _, field := range []*string{&step.Input, &step.Output, &step.Thinking, &step.Error, &step.RawError} {
		var cut bool
		*field, cut = clipText(*field)
		step.Truncated = step.Truncated || cut
	}
	step.Title, _ = clipText(step.Title)
	step.Summary, _ = clipText(step.Summary)
	if !json.Valid(step.Request) {
		step.Request = nil
	}
	if !json.Valid(step.Response) {
		step.Response = nil
	}
}

func (a *App) AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) (models.AgentStep, error) {
	if step.ID == uuid.Nil {
		step.ID = uuid.New()
	}
	for attempt := 1; ; attempt++ {
		added, err := a.addStep(ctx, runID, step)
		if !errors.Is(err, gorm.ErrDuplicatedKey) || attempt == stepAttempts {
			return added, err
		}
	}
}

func (a *App) addStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) (models.AgentStep, error) {
	step.RunID = runID
	clipStep(&step)
	if step.StartedAt.IsZero() {
		step.StartedAt = time.Now().UTC()
	}
	var run models.AgentRun
	var duplicate *models.AgentStep
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", runID).First(&run).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var same models.AgentStep
		if err := tx.Where("id = ? AND run_id = ?", step.ID, runID).First(&same).Error; err == nil {
			duplicate = &same
			return nil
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
		run.ReasoningTokens += step.ReasoningTokens
		run.CostUSD += step.CostUSD
		run.LastAt = time.Now().UTC()
		switch step.Kind {
		case models.StepModel:
			run.ModelCalls++
			run.Model = cmp.Or(step.Model, step.Name)
		case models.StepTool, models.StepSkill:
			run.ToolCalls++
		}
		return tx.Model(&models.AgentRun{}).Where("id = ?", runID).Updates(map[string]any{
			"prompt_tokens": run.PromptTokens, "completion_tokens": run.CompletionTokens, "cached_tokens": run.CachedTokens,
			"reasoning_tokens": run.ReasoningTokens, "cost_usd": run.CostUSD, "model_calls": run.ModelCalls,
			"tool_calls": run.ToolCalls, "model": run.Model, "last_at": run.LastAt,
		}).Error
	})
	if err != nil {
		return step, fmt.Errorf("шаг прогона: %w", err)
	}
	if duplicate != nil {
		return duplicate.Light(), nil
	}
	run.Steps = nil
	light := step.Light()
	a.publish(models.ChatEvent{Type: models.ChatEventStep, ChatID: run.ChatID, Run: &run, Step: &light})
	return light, nil
}

func (a *App) FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) (models.AgentRun, error) {
	switch in.Status {
	case models.RunDone, models.RunSkipped, models.RunFailed:
	default:
		return models.AgentRun{}, fmt.Errorf("%w: статус прогона %q", models.ErrInvalid, in.Status)
	}
	now := time.Now().UTC()
	result, _ := clipText(in.Result)
	updates := map[string]any{"status": in.Status, "result": result, "finished_at": now, "last_at": now}
	if len(in.Data) > 0 && json.Valid(in.Data) {
		updates["data"] = in.Data
	}
	res := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Where("id = ?", runID).Updates(updates)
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

func lightSteps(tx *gorm.DB) *gorm.DB {
	return tx.Select(strings.Join(models.StepLightColumns, ", ")).Order("seq")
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
	err := db.Preload("Steps", lightSteps).Order("started_at DESC").Limit(q.Limit).Find(&runs).Error
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	for i, j := 0, len(runs)-1; i < j; i, j = i+1, j-1 {
		runs[i], runs[j] = runs[j], runs[i]
	}
	return runs, nil
}

func (a *App) Run(ctx context.Context, chatID int64, id uuid.UUID) (models.AgentRun, error) {
	var run models.AgentRun
	err := a.DB.WithContext(ctx).Preload("Steps", func(tx *gorm.DB) *gorm.DB { return tx.Order("seq") }).
		Where("id = ? AND chat_id = ?", id, chatID).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return run, ErrNotFound
	}
	if err != nil {
		return run, fmt.Errorf("load run: %w", err)
	}
	for i := range run.Steps {
		run.Steps[i].Details = run.Steps[i].HasDetails()
	}
	return run, nil
}

func (a *App) ThreadList(ctx context.Context, chatID int64) ([]models.ThreadSummary, error) {
	type row struct {
		Thread string
		Runs   int
		models.Tokens
	}
	var rows []row
	err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).
		Select("thread, COUNT(*) AS runs, SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens, SUM(cached_tokens) AS cached_tokens, SUM(reasoning_tokens) AS reasoning_tokens, SUM(cost_usd) AS cost_usd").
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
		if err := a.DB.WithContext(ctx).Select("title, status, last_at").Where("chat_id = ? AND thread = ?", chatID, t.ID).
			Order("last_at DESC").Limit(1).Find(&last).Error; err == nil && !last.LastAt.IsZero() {
			at := last.LastAt
			s.LastAt, s.LastTitle, s.LastStatus = &at, last.Title, last.Status
		}
		var running int64
		if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).
			Where("chat_id = ? AND thread = ? AND status = ? AND last_at >= ?", chatID, t.ID, models.RunRunning, time.Now().UTC().Add(-abandonedAfter)).
			Count(&running).Error; err == nil {
			s.Running = running > 0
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
	sum := "COALESCE(SUM(model_calls), 0) AS model_calls, COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens, COALESCE(SUM(completion_tokens), 0) AS completion_tokens, COALESCE(SUM(cached_tokens), 0) AS cached_tokens, COALESCE(SUM(reasoning_tokens), 0) AS reasoning_tokens, COALESCE(SUM(cost_usd), 0) AS cost_usd"
	for _, period := range []*models.UsagePeriod{&out.Today, &out.Month} {
		since := period.Since
		if err := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Select(sum).
			Where("chat_id = ? AND started_at >= ?", chatID, since.UTC()).Scan(period).Error; err != nil {
			return out, fmt.Errorf("usage: %w", err)
		}
		period.Since = since
	}
	out.Models = []models.UsageByModel{}
	if err := a.DB.WithContext(ctx).Table("agent_steps AS s").Joins("JOIN agent_runs AS r ON r.id = s.run_id").
		Select(usageByModel).
		Where("r.chat_id = ? AND r.started_at >= ? AND s.kind = ?", chatID, out.Month.Since.UTC(), models.StepModel).
		Group(stepModel).Order("cost_usd DESC, model").Scan(&out.Models).Error; err != nil {
		return out, fmt.Errorf("usage by model: %w", err)
	}
	return out, nil
}

func (a *App) recordRun(ctx context.Context, run models.AgentRun, finish models.RunFinish, steps ...models.AgentStep) uuid.UUID {
	started, err := a.StartRun(ctx, run)
	if err != nil {
		a.Log.Warn("запись фонового шага", zap.String("kind", run.Kind), zap.Error(err))
		return uuid.Nil
	}
	for _, s := range steps {
		if _, err := a.AddStep(ctx, started.ID, s); err != nil {
			a.Log.Warn("запись фонового шага", zap.String("kind", run.Kind), zap.Error(err))
		}
	}
	if _, err := a.FinishRun(ctx, started.ID, finish); err != nil {
		a.Log.Warn("запись фонового шага", zap.String("kind", run.Kind), zap.Error(err))
	}
	return started.ID
}

func (a *App) record(ctx context.Context, chatID int64, thread, kind, title, status, result string, steps ...models.AgentStep) uuid.UUID {
	return a.recordRun(ctx, models.AgentRun{ChatID: chatID, Thread: thread, Kind: kind, Title: title}, models.RunFinish{Status: status, Result: result}, steps...)
}

func logStep(name, output string) models.AgentStep {
	return models.AgentStep{Kind: models.StepLog, Name: name, Title: name, Output: output}
}

func (a *App) recordOnChange(ctx context.Context, chatID int64, thread, kind, title, status, result string, steps ...models.AgentStep) {
	var last models.AgentRun
	err := a.DB.WithContext(ctx).Select("status, result").Where("chat_id = ? AND thread = ? AND kind = ?", chatID, thread, kind).
		Order("started_at DESC").Limit(1).Find(&last).Error
	clipped, _ := clipText(result)
	if err == nil && last.Status == status && last.Result == clipped {
		return
	}
	a.record(ctx, chatID, thread, kind, title, status, result, steps...)
}

func (a *App) closeAbandonedRuns(ctx context.Context) {
	now := time.Now().UTC()
	var runs []models.AgentRun
	if err := a.DB.WithContext(ctx).Where("status = ? AND last_at < ?", models.RunRunning, now.Add(-abandonedAfter)).Find(&runs).Error; err != nil {
		a.Log.Warn("закрытие прерванных прогонов", zap.Error(err))
		return
	}
	for _, run := range runs {
		res := a.DB.WithContext(ctx).Model(&models.AgentRun{}).Where("id = ? AND status = ?", run.ID, models.RunRunning).
			Updates(map[string]any{"status": models.RunFailed, "result": "прервано перезапуском", "finished_at": now, "last_at": now})
		if res.Error != nil {
			a.Log.Warn("закрытие прерванных прогонов", zap.Error(res.Error))
			continue
		}
		if res.RowsAffected == 0 {
			continue
		}
		run.Status, run.Result, run.FinishedAt, run.LastAt = models.RunFailed, "прервано перезапуском", &now, now
		a.publish(models.ChatEvent{Type: models.ChatEventRun, ChatID: run.ChatID, Run: &run})
	}
}
