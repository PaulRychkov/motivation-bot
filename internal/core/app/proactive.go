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

func (a *App) RunProactivePoller(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(a.Cfg.ProactivePollSec) * time.Second)
	defer ticker.Stop()
	a.proactiveTick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.proactiveTick(ctx)
		}
	}
}

func (a *App) proactiveTick(ctx context.Context) {
	var profiles []models.ChatProfile
	if err := a.DB.WithContext(ctx).Find(&profiles).Error; err != nil {
		return
	}
	if len(profiles) == 0 {
		return
	}
	a.checkPhoneApps(ctx, profiles)
	tasks, err := a.Tasks.Tasks(ctx)
	if err != nil {
		a.Log.Warn("проактивный опрос: tasks недоступен", zap.Error(err))
		return
	}
	byID := make(map[string]map[string]any, len(tasks))
	for _, t := range tasks {
		if id, _ := t["id"].(string); id != "" {
			byID[id] = t
		}
	}

	now := time.Now().UTC()
	for _, p := range profiles {
		loc, err := time.LoadLocation(p.Timezone)
		if err != nil {
			continue
		}
		a.syncOffline(ctx, p, loc, now)
		localDate := logic.LocalDate(now, loc)
		localMin := logic.LocalMinutes(now, loc)
		silent := logic.IsPaused(p.PausedUntil, localDate) || logic.InQuietHours(p.QuietStartMin, p.QuietEndMin, localMin)
		a.syncWorkouts(ctx, p, loc, now, silent)
		a.syncBody(ctx, p, loc)
		if silent {
			continue
		}
		occs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "pending")
		if err != nil {
			a.Log.Warn("проактивный опрос: occurrences недоступны", zap.Error(err))
			continue
		}
		dayOccs, err := a.Tasks.Occurrences(ctx, localDate, localDate, "")
		if err != nil {
			dayOccs = occs
		}
		day := a.eventDay(ctx, p, loc, now, localDate, byID, dayOccs)
		a.askEventStarts(ctx, p, now, localDate, localMin, day, occs)
		a.correctClaims(ctx, p, loc, now, day)
		a.remindMeetingsSoon(ctx, p, loc, now, byID, occs, localMin, localDate)
		a.maybeWorkNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
	}
}

const (
	stageSoon       = "soon"
	stageStart      = "start"
	stageNoPomodoro = "no_pomodoro"
	stageResume     = "resume"
)

func reasonForStage(stage string) string {
	switch stage {
	case stageStart:
		return "meeting_start"
	case stageNoPomodoro:
		return "meeting_no_pomodoro"
	case stageResume:
		return "meeting_resume"
	default:
		return "meeting_soon"
	}
}

func (a *App) remindMeetingsSoon(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localMin int, localDate string) {
	lead := a.Cfg.MeetingLeadMin
	if lead <= 0 {
		lead = 15
	}
	silence := a.Cfg.MeetingSilenceMin
	if silence <= 0 {
		silence = 7
	}
	for _, occ := range occs {
		taskID, _ := occ["task_id"].(string)
		task, ok := byID[taskID]
		if !ok || !taskOpen(task) {
			continue
		}
		startRaw, ok := task["start_time_minutes"].(float64)
		if !ok {
			continue
		}
		maxDur := a.Cfg.MeetingMaxDurMin
		if maxDur <= 0 {
			maxDur = 240
		}
		if durRaw, ok := task["estimated_duration_minutes"].(float64); ok && int(durRaw) > maxDur {
			continue
		}
		start := int(startRaw)
		title, _ := task["title"].(string)
		requires := requiresPomodoro(task)
		if !requires {
			if localMin < start-lead || localMin >= start {
				continue
			}
			if _, busy := eventAt(byID, occs, localMin, taskID, true); busy {
				continue
			}
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, start-localMin, stageSoon, false)
			continue
		}
		snoozed, released := a.taskSnoozed(ctx, p, taskID, localDate, now)
		if snoozed {
			continue
		}
		if released {
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, localMin-start, stageResume, true)
			continue
		}
		switch {
		case localMin >= start-lead && localMin < start:
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, start-localMin, stageSoon, true)
		case localMin >= start && localMin <= start+1:
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, 0, stageStart, true)
		case localMin >= start+silence && localMin <= start+silence*4:
			if !logic.Muted(p.MutedUntil, now) && !a.focusRunningSince(ctx, loc, start-lead) {
				a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, localMin-start, stageNoPomodoro, true)
			}
		}
	}
}

func requiresPomodoro(task map[string]any) bool {
	if v, ok := task["requires_pomodoro"].(bool); ok {
		return v
	}
	return true
}

func eventAt(byID map[string]map[string]any, occs []map[string]any, minute int, exceptTaskID string, withPomodoro bool) (string, bool) {
	for _, occ := range occs {
		taskID, _ := occ["task_id"].(string)
		if taskID == exceptTaskID {
			continue
		}
		task, ok := byID[taskID]
		if !ok || !taskOpen(task) || (!withPomodoro && requiresPomodoro(task)) {
			continue
		}
		startRaw, ok := task["start_time_minutes"].(float64)
		if !ok {
			continue
		}
		durRaw, _ := task["estimated_duration_minutes"].(float64)
		start := int(startRaw)
		if minute >= start && minute < start+int(durRaw) {
			title, _ := task["title"].(string)
			return title, true
		}
	}
	return "", false
}

func (a *App) focusRunningSince(ctx context.Context, loc *time.Location, sinceMin int) bool {
	if a.Pomo == nil {
		return false
	}
	st, err := a.Pomo.State(ctx)
	if err != nil {
		a.Log.Warn("состояние помидора недоступно", zap.Error(err))
		return true
	}
	if st == nil || st.Phase != "focus" {
		return false
	}
	if st.StartedAt == nil {
		return true
	}
	return logic.LocalMinutes(*st.StartedAt, loc) >= sinceMin
}

func (a *App) createMeetingReminder(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, taskID, title, localDate string, startMin, minutesUntil int, stage string, requires bool) {
	var cnt int64
	a.DB.WithContext(ctx).Model(&models.Intervention{}).
		Where("chat_profile_id = ? AND kind = ? AND task_source = ? AND task_external_id = ? AND target_date = ? AND stage IS NOT DISTINCT FROM ?",
			p.ID, models.KindDeadlineReminder, models.SourceTasks, taskID, localDate, stage).Count(&cnt)
	if cnt > 0 {
		return
	}
	src := models.SourceTasks
	tid := taskID
	td := localDate
	if _, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:           models.KindDeadlineReminder,
		TriggeredBy:    models.TriggerSchedule,
		TaskSource:     &src,
		TaskExternalID: &tid,
		TargetDate:     &td,
		Stage:          &stage,
		Context: map[string]any{
			"reason":            reasonForStage(stage),
			"stage":             stage,
			"task_title":        title,
			"start_time":        fmt.Sprintf("%02d:%02d", startMin/60, startMin%60),
			"minutes_until":     minutesUntil,
			"requires_pomodoro": requires,
		},
	}); err != nil {
		a.Log.Error("напоминание о митинге", zap.Error(err))
		return
	}
	a.Log.Info("напоминание о митинге", zap.String("task", title), zap.Int("через_мин", minutesUntil))
}

func (a *App) maybeWorkNudge(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localDate string, localMin int, day logic.EventDay) {
	if logic.Muted(p.MutedUntil, now) || logic.InDailyWindow(localMin, a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin) {
		return
	}
	if _, busy := day.Busy(now); busy {
		return
	}

	pending, titles := pendingWork(byID, occs)
	if pending == 0 {
		return
	}

	gap := a.Cfg.WorkNudgePomodoroGapMin
	if gap <= 0 {
		gap = 90
	}
	last := a.lastActivityAt(ctx, day, now)
	if !last.IsZero() && now.Sub(last) < time.Duration(gap)*time.Minute {
		return
	}
	if a.laptopBusy(ctx) {
		return
	}

	activity, err := a.PhoneActivity(ctx, p.ChatID)
	if err != nil {
		return
	}
	phoneActive := activity.UpdatedAt != nil && now.Sub(*activity.UpdatedAt) < 25*time.Minute &&
		(activity.NowDistractingMinutes > 0 || activity.LastHourDistractingMinutes >= a.Cfg.WorkNudgePhoneMin)
	if !phoneActive {
		return
	}

	if !a.nudgeCooldownPassed(ctx, p.ChatID, localDate, now, a.Cfg.WorkNudgeCooldownMin, 90) {
		return
	}

	reqCtx := map[string]any{
		"reason":              "work_nudge",
		"pending_count":       pending,
		"pending_titles":      titles,
		"distracting_minutes": activity.LastHourDistractingMinutes,
		"top_apps":            activity.TopApps,
	}
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:        models.KindQuestion,
		TriggeredBy: models.TriggerSchedule,
		Context:     reqCtx,
	})
	if err != nil {
		a.Log.Error("нудж по работе", zap.Error(err))
		return
	}
	if iv == nil {
		return
	}
	a.setNudgeAt(ctx, workNudgeKey(p.ChatID), localDate, now)
	claimFrom := now.Add(-time.Hour)
	if !last.IsZero() && last.After(claimFrom) {
		claimFrom = last
	}
	a.recordClaim(ctx, iv, "work_nudge", claimFrom, now, day)
	a.Log.Info("нудж по работе",
		zap.Int("дел", pending), zap.Int("отвлечение_за_час", activity.LastHourDistractingMinutes))
}

func (a *App) maybeStallNudge(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localDate string, localMin int, day logic.EventDay) {
	if logic.Muted(p.MutedUntil, now) || logic.InDailyWindow(localMin, a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin) {
		return
	}
	gap := a.Cfg.StallGapMin
	if gap <= 0 {
		gap = 120
	}
	since := p.MorningPlanMin
	if end, ok := day.LastOfflineEnd(now); ok && logic.LocalDate(end, loc) == localDate {
		if m := logic.LocalMinutes(end, loc); m > since {
			since = m
		}
	}
	if localMin < since+gap {
		return
	}
	if _, busy := day.Busy(now); busy {
		return
	}
	pending, titles := pendingWork(byID, occs)
	if pending == 0 {
		return
	}
	last := a.lastActivityAt(ctx, day, now)
	if !last.IsZero() && now.Sub(last) < time.Duration(gap)*time.Minute {
		return
	}
	if a.laptopBusy(ctx) {
		return
	}
	if a.blind(ctx, p.ChatID, now) {
		a.Log.Info("нудж по простою пропущен: ни ноутбук, ни телефон не присылают данные")
		return
	}
	if !a.nudgeCooldownPassed(ctx, p.ChatID, localDate, now, a.Cfg.StallCooldownMin, 150) {
		return
	}
	stallMin := localMin - since
	if !last.IsZero() && int(now.Sub(last).Minutes()) < stallMin {
		stallMin = int(now.Sub(last).Minutes())
	}
	reqCtx := map[string]any{
		"reason":         "stall_nudge",
		"pending_count":  pending,
		"pending_titles": titles,
		"stall_minutes":  stallMin,
	}
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:        models.KindQuestion,
		TriggeredBy: models.TriggerSchedule,
		Context:     reqCtx,
	})
	if err != nil {
		a.Log.Error("нудж по простою", zap.Error(err))
		return
	}
	if iv == nil {
		return
	}
	a.setNudgeAt(ctx, stallNudgeKey(p.ChatID), localDate, now)
	a.recordClaim(ctx, iv, "stall_nudge", now.Add(-time.Duration(stallMin)*time.Minute), now, day)
	a.Log.Info("нудж по простою", zap.Int("дел", pending), zap.Int("минут_без_помидоров", stallMin))
}

func pendingWork(byID map[string]map[string]any, occs []map[string]any) (int, []string) {
	count := 0
	titles := make([]string, 0, 3)
	for _, occ := range occs {
		taskID, _ := occ["task_id"].(string)
		task, ok := byID[taskID]
		if !ok || !taskOpen(task) {
			continue
		}
		if _, isEvent := task["start_time_minutes"].(float64); isEvent {
			continue
		}
		count++
		if title, _ := task["title"].(string); title != "" && len(titles) < 3 {
			titles = append(titles, title)
		}
	}
	return count, titles
}

// lastActivityAt is the latest sign of useful activity: a pomodoro event or a useful realized event
// such as the gym, which counts like a pomodoro for the "no work for too long" nudges.
func (a *App) lastActivityAt(ctx context.Context, day logic.EventDay, now time.Time) time.Time {
	last := a.lastPomodoroAt(ctx)
	if useful, ok := day.LastUseful(now); ok && useful.After(last) {
		last = useful
	}
	return last
}

func (a *App) lastPomodoroAt(ctx context.Context) time.Time {
	var ev models.InboxEvent
	err := a.DB.WithContext(ctx).
		Where("source = ?", models.SourcePomodoro).
		Order("occurred_at DESC").First(&ev).Error
	if err != nil {
		return time.Time{}
	}
	return ev.OccurredAt
}

func (a *App) nudgeCooldownPassed(ctx context.Context, chatID int64, localDate string, now time.Time, cooldownMin, defMin int) bool {
	cooldown := cooldownMin
	if cooldown <= 0 {
		cooldown = defMin
	}
	last := a.lastNudgeAt(ctx, chatID, localDate)
	return last.IsZero() || now.Sub(last) >= time.Duration(cooldown)*time.Minute
}

func (a *App) lastNudgeAt(ctx context.Context, chatID int64, localDate string) time.Time {
	var latest time.Time
	for _, key := range []string{workNudgeKey(chatID), stallNudgeKey(chatID), laptopRestNudgeKey(chatID)} {
		if at := a.nudgeAt(ctx, key, localDate); at.After(latest) {
			latest = at
		}
	}
	return latest
}

func (a *App) nudgeAt(ctx context.Context, key, localDate string) time.Time {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", key).First(&note).Error; err != nil {
		return time.Time{}
	}
	var v struct {
		Date string    `json:"date"`
		At   time.Time `json:"at"`
	}
	if json.Unmarshal(note.Value, &v) != nil || v.Date != localDate {
		return time.Time{}
	}
	return v.At
}

func (a *App) maybeLaptopRestNudge(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localDate string, localMin int, day logic.EventDay) {
	if logic.Muted(p.MutedUntil, now) || localMin < p.MorningPlanMin || localMin >= p.EveningReviewMin {
		return
	}
	if logic.InDailyWindow(localMin, a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin) {
		return
	}
	if _, busy := day.Busy(now); busy {
		return
	}
	st, err := a.laptopStatus(ctx)
	if err != nil {
		a.Log.Debug("активность ноутбука недоступна", zap.Error(err))
		return
	}
	restMin, rest := laptopRestMinutes(st, now)
	if !rest || restMin < positiveOr(a.Cfg.LaptopRestNudgeMin, 20) {
		return
	}
	if a.pomodoroOnBreak(ctx) {
		return
	}
	key := laptopRestNudgeKey(p.ChatID)
	if last := a.nudgeAt(ctx, key, localDate); !last.IsZero() && now.Sub(last) < time.Duration(positiveOr(a.Cfg.LaptopRestCooldownMin, 30))*time.Minute {
		return
	}
	_, titles := pendingWork(byID, occs)
	iv, err := a.createIntervention(ctx, p, loc, now, createParams{
		Kind:        models.KindQuestion,
		TriggeredBy: models.TriggerSchedule,
		Context: map[string]any{
			"reason":         "laptop_rest",
			"rest_minutes":   restMin,
			"activity":       st.Activity,
			"category":       st.Category,
			"app":            st.App,
			"title":          st.Title,
			"pending_titles": titles,
		},
	})
	if err != nil {
		a.Log.Error("нудж по отдыху на ноутбуке", zap.Error(err))
		return
	}
	if iv == nil {
		return
	}
	a.setNudgeAt(ctx, key, localDate, now)
	a.recordClaim(ctx, iv, "laptop_rest", now.Add(-time.Duration(restMin)*time.Minute), now, day)
	a.Log.Info("нудж по отдыху на ноутбуке", zap.Int("минут_отдыха", restMin), zap.String("активность", st.Activity))
}

func (a *App) laptopSources() []*pomoclient.Client {
	var out []*pomoclient.Client
	for _, c := range []*pomoclient.Client{a.Pomo, a.PomoReport} {
		if c != nil {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) laptopStatus(ctx context.Context) (*pomoclient.ActivityStatus, error) {
	var found *pomoclient.ActivityStatus
	lastErr := fmt.Errorf("no laptop source configured")
	for _, c := range a.laptopSources() {
		st, err := c.ActivityStatus(ctx)
		if err != nil {
			lastErr = err
			continue
		}
		if st != nil && st.Tracking {
			return st, nil
		}
		found = st
	}
	if found != nil {
		return found, nil
	}
	return nil, lastErr
}

func (a *App) blind(ctx context.Context, chatID int64, now time.Time) bool {
	if st, err := a.laptopStatus(ctx); err == nil && st != nil && st.Tracking {
		return false
	}
	return logic.PhoneSilent(a.phoneAppState(ctx, chatID), now, a.phoneAppSilent())
}

func (a *App) laptopBusy(ctx context.Context) bool {
	st, err := a.laptopStatus(ctx)
	return err == nil && st != nil && st.Tracking && logic.LaptopKindBusy(st.Kind)
}

func (a *App) pomodoroOnBreak(ctx context.Context) bool {
	for _, c := range a.laptopSources() {
		st, err := c.State(ctx)
		if err != nil || st == nil {
			continue
		}
		return st.Phase == "short_break" || st.Phase == "long_break"
	}
	return false
}

func laptopRestMinutes(st *pomoclient.ActivityStatus, now time.Time) (int, bool) {
	if st == nil || !st.Tracking || st.Kind != "rest" || st.RestSince == nil || st.RestSince.After(now) {
		return 0, false
	}
	return int(now.Sub(*st.RestSince) / time.Minute), true
}

func positiveOr(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

func (a *App) setNudgeAt(ctx context.Context, key, localDate string, now time.Time) {
	b, err := json.Marshal(map[string]any{"date": localDate, "at": now})
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, key, b, nil); err != nil {
		a.Log.Warn("сохранение времени нуджа", zap.Error(err))
	}
}

func workNudgeKey(chatID int64) string {
	return fmt.Sprintf("work_nudge:%d", chatID)
}

func stallNudgeKey(chatID int64) string {
	return fmt.Sprintf("stall_nudge:%d", chatID)
}

func laptopRestNudgeKey(chatID int64) string {
	return fmt.Sprintf("laptop_rest_nudge:%d", chatID)
}
