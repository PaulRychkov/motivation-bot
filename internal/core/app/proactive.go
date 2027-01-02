package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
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
	a.markAlive(ctx, time.Now().UTC())
	a.tellOutage(ctx, profiles, time.Now().UTC())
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
		p = a.onDay(ctx, p, localDate)
		quiet := silenceReason(p, localDate, localMin)
		a.syncWorkouts(ctx, p, loc, now)
		a.closeTrainedEvents(ctx, p, loc, now, byID)
		a.syncBody(ctx, p, loc)
		a.refreshDayReports(ctx, p, loc, now)
		if quiet != "" {
			a.holdBack(ctx, p, loc, kindSilence, "Не писал", quiet)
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
		a.askEventStarts(ctx, p, now, localDate, localMin, day, dayOccs)
		a.correctClaims(ctx, p, loc, now, day)
		a.remindMeetingsSoon(ctx, p, loc, now, byID, occs, localMin, localDate)
		a.maybeWorkNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
	}
}

const (
	workNudgeSubject  = "Не писал о работе"
	stallNudgeSubject = "Не писал о простое"

	unsentNudgePauseMin = 60
	lastWorkLooksBack   = 12 * time.Hour
	laptopRestSubject   = "Не писал об отдыхе за ноутбуком"

	reasonMuted        = "ты просил не напоминать"
	reasonRestWindow   = "время без напоминаний"
	reasonLateSnapshot = "сводка с телефона пришла с опозданием"
	reasonNoPending    = "дел на сегодня нет"
	reasonRecentWork   = "недавно шла работа"
	reasonLaptopBusy   = "ноутбук занят"
	reasonTooSoon      = "слишком рано после прошлого напоминания"
)

const (
	stageSoon       = "soon"
	stageStart      = "start"
	stageNoPomodoro = "no_pomodoro"
	stageResume     = "resume"
	stageMoment     = "moment"
)

func reasonForStage(stage string) string {
	switch stage {
	case stageStart, stageMoment:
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
		snoozed, released := a.taskSnoozed(ctx, p, taskID, localDate, now)
		if snoozed {
			if localMin >= start-lead && localMin <= start+silence*4 {
				a.holdBack(ctx, p, loc, kindMeeting, meetingSubject(title), "ты просил подождать")
			}
			continue
		}
		if released {
			if confirm, _ := task["confirm_start"].(bool); requires || !confirm {
				a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, localMin-start, stageResume, requires)
			}
			continue
		}
		if isMoment(task) {
			if localMin >= start && localMin <= start+silence {
				a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, 0, stageMoment, false)
			}
			continue
		}
		if !requires {
			if localMin < start-lead || localMin >= start {
				continue
			}
			if other, busy := eventAt(byID, occs, localMin, taskID, true); busy {
				a.holdBack(ctx, p, loc, kindMeeting, meetingSubject(title), "в это время идёт «"+other+"»")
				continue
			}
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, start-localMin, stageSoon, false)
			continue
		}
		switch {
		case localMin >= start-lead && localMin < start:
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, start-localMin, stageSoon, true)
		case localMin >= start && localMin <= start+1:
			a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, 0, stageStart, true)
		case localMin >= start+silence && localMin <= start+silence*4:
			switch {
			case logic.Muted(p.MutedUntil, now):
				a.holdBack(ctx, p, loc, kindMeeting, meetingSubject(title), reasonMuted)
			case a.focusRunningSince(ctx, loc, start-lead):
				a.holdBack(ctx, p, loc, kindMeeting, meetingSubject(title), "помидор уже идёт")
			default:
				a.createMeetingReminder(ctx, p, loc, now, taskID, title, localDate, start, localMin-start, stageNoPomodoro, true)
			}
		}
	}
}

func meetingSubject(title string) string {
	return "Не напоминал о «" + title + "»"
}

func (a *App) nudgeBlocked(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, localMin int, day logic.EventDay, kind, subject string) bool {
	switch {
	case logic.Muted(p.MutedUntil, now):
		a.holdBack(ctx, p, loc, kind, subject, reasonMuted)
	case logic.InDailyWindow(localMin, a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin):
		a.holdBack(ctx, p, loc, kind, subject, reasonRestWindow)
	default:
		busy, ok := day.Busy(now)
		if !ok {
			return false
		}
		a.holdBack(ctx, p, loc, kind, subject, "идёт «"+busy+"»")
	}
	return true
}

func isMoment(task map[string]any) bool {
	lasts, ok := task["estimated_duration_minutes"].(float64)
	return ok && lasts > 0 && int(lasts) <= logic.MomentMaxMin && !requiresPomodoro(task)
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
	if stage != stageResume {
		a.DB.WithContext(ctx).Model(&models.Intervention{}).
			Where("chat_profile_id = ? AND kind = ? AND task_source = ? AND task_external_id = ? AND target_date = ? AND stage IS NOT DISTINCT FROM ?",
				p.ID, models.KindDeadlineReminder, models.SourceTasks, taskID, localDate, stage).Count(&cnt)
	}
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
	if a.nudgeBlocked(ctx, p, loc, now, localMin, day, kindWorkNudge, workNudgeSubject) {
		return
	}

	pending, titles := pendingWork(byID, occs)
	if pending == 0 {
		a.holdBack(ctx, p, loc, kindWorkNudge, workNudgeSubject, reasonNoPending)
		return
	}

	gap := a.Cfg.WorkNudgePomodoroGapMin
	if gap <= 0 {
		gap = 90
	}
	last := a.lastActivityAt(ctx, day, now)
	if !last.IsZero() && now.Sub(last) < time.Duration(gap)*time.Minute {
		a.holdBack(ctx, p, loc, kindWorkNudge, workNudgeSubject, reasonRecentWork)
		return
	}
	if a.laptopBusy(ctx) {
		a.holdBack(ctx, p, loc, kindWorkNudge, workNudgeSubject, reasonLaptopBusy)
		return
	}

	activity, err := a.PhoneActivity(ctx, p.ChatID)
	if err != nil {
		a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindWorkNudge, workNudgeSubject+": не удалось узнать, чем занят телефон", err.Error())
		return
	}
	phoneActive := activity.UpdatedAt != nil && now.Sub(*activity.UpdatedAt) < 25*time.Minute &&
		(activity.NowDistractingMinutes > 0 || activity.LastHourDistractingMinutes >= a.Cfg.WorkNudgePhoneMin)
	if !phoneActive {
		a.holdBack(ctx, p, loc, kindWorkNudge, workNudgeSubject, "телефон не отвлекает")
		return
	}

	if !a.nudgeCooldownPassed(ctx, p.ChatID, localDate, now, a.Cfg.WorkNudgeCooldownMin, 90) {
		a.holdBack(ctx, p, loc, kindWorkNudge, workNudgeSubject, reasonTooSoon)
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
		a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindWorkNudge, "Не удалось написать о работе", err.Error())
		return
	}
	if iv == nil {
		return
	}
	a.rememberNudge(ctx, workNudgeKey(p.ChatID), localDate, iv.ID, now)
	claimFrom := now.Add(-time.Hour)
	if !last.IsZero() && last.After(claimFrom) {
		claimFrom = last
	}
	a.recordClaim(ctx, iv, "work_nudge", claimFrom, now, day)
	a.Log.Info("нудж по работе",
		zap.Int("дел", pending), zap.Int("отвлечение_за_час", activity.LastHourDistractingMinutes))
}

func (a *App) maybeStallNudge(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localDate string, localMin int, day logic.EventDay) {
	if a.nudgeBlocked(ctx, p, loc, now, localMin, day, kindStallNudge, stallNudgeSubject) {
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
	if wake := a.presence(ctx, p.ChatID, loc, now).Wake; wake.Source != logic.WakeByPlan && logic.LocalDate(wake.At, loc) == localDate {
		since = max(since, logic.LocalMinutes(wake.At, loc))
	}
	if localMin < since+gap {
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, "ещё рано, простой не набрался")
		return
	}
	pending, titles := pendingWork(byID, occs)
	if pending == 0 {
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, reasonNoPending)
		return
	}
	last := a.lastActivityAt(ctx, day, now)
	if !last.IsZero() && now.Sub(last) < time.Duration(gap)*time.Minute {
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, reasonRecentWork)
		return
	}
	if a.laptopBusy(ctx) {
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, reasonLaptopBusy)
		return
	}
	if a.blind(ctx, p.ChatID, now) {
		a.Log.Info("нудж по простою пропущен: ни ноутбук, ни телефон не присылают данные")
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, "ни ноутбук, ни телефон не присылают данные")
		return
	}
	if !a.nudgeCooldownPassed(ctx, p.ChatID, localDate, now, a.Cfg.StallCooldownMin, 120) {
		a.holdBack(ctx, p, loc, kindStallNudge, stallNudgeSubject, reasonTooSoon)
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
		a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindStallNudge, "Не удалось написать о простое", err.Error())
		return
	}
	if iv == nil {
		return
	}
	a.rememberNudge(ctx, stallNudgeKey(p.ChatID), localDate, iv.ID, now)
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

func (a *App) lastActivityAt(ctx context.Context, day logic.EventDay, now time.Time) time.Time {
	last := a.lastPomodoroAt(ctx)
	if useful, ok := day.LastUseful(now); ok && useful.After(last) {
		last = useful
	}
	sessions, err := a.sessions(ctx, now.Add(-lastWorkLooksBack), now)
	if err != nil {
		return last
	}
	for _, s := range sessions {
		if worked, ok := s.WorkedUntil(now); ok && worked.After(last) {
			last = worked
		}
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
	for _, key := range []string{workNudgeKey(chatID), stallNudgeKey(chatID), laptopRestNudgeKey(chatID)} {
		last := a.lastNudge(ctx, key, localDate)
		pause := cooldown
		if !last.At.IsZero() && !a.reachedDialog(ctx, last.Intervention) {
			pause = min(cooldown, unsentNudgePauseMin)
		}
		if !last.At.IsZero() && now.Sub(last.At) < time.Duration(pause)*time.Minute {
			return false
		}
	}
	return true
}

type nudge struct {
	Date         string    `json:"date"`
	At           time.Time `json:"at"`
	Intervention uuid.UUID `json:"intervention"`
}

func (a *App) lastNudge(ctx context.Context, key, localDate string) nudge {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", key).First(&note).Error; err != nil {
		return nudge{}
	}
	var last nudge
	if json.Unmarshal(note.Value, &last) != nil || last.Date != localDate {
		return nudge{}
	}
	return last
}

func (a *App) reachedDialog(ctx context.Context, intervention uuid.UUID) bool {
	shown, err := a.shownInDialog(ctx, intervention)
	return err != nil || shown != nil
}

func (a *App) maybeLaptopRestNudge(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time, byID map[string]map[string]any, occs []map[string]any, localDate string, localMin int, day logic.EventDay) {
	if len(a.laptopSources()) == 0 {
		return
	}
	if localMin < p.MorningPlanMin || localMin >= p.EveningReviewMin {
		a.holdBack(ctx, p, loc, kindLaptopRest, laptopRestSubject, "день ещё не начался или уже закончился")
		return
	}
	if a.nudgeBlocked(ctx, p, loc, now, localMin, day, kindLaptopRest, laptopRestSubject) {
		return
	}
	st, err := a.laptopStatus(ctx)
	if err != nil {
		a.Log.Debug("активность ноутбука недоступна", zap.Error(err))
		a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindLaptopRest, laptopRestSubject+": ноутбук не отвечает", err.Error())
		return
	}
	restMin, rest := laptopRestMinutes(st, now)
	if !rest {
		a.holdBack(ctx, p, loc, kindLaptopRest, laptopRestSubject, "отдыха за ноутбуком нет")
		return
	}
	if least := positiveOr(a.Cfg.LaptopRestNudgeMin, 20); restMin < least {
		a.holdBack(ctx, p, loc, kindLaptopRest, laptopRestSubject, fmt.Sprintf("отдых идёт меньше %s", texts.Minutes(least)))
		return
	}
	if a.pomodoroOnBreak(ctx) {
		a.holdBack(ctx, p, loc, kindLaptopRest, laptopRestSubject, "идёт перерыв помидора")
		return
	}
	key := laptopRestNudgeKey(p.ChatID)
	if last := a.lastNudge(ctx, key, localDate).At; !last.IsZero() && now.Sub(last) < time.Duration(positiveOr(a.Cfg.LaptopRestCooldownMin, 30))*time.Minute {
		a.holdBack(ctx, p, loc, kindLaptopRest, laptopRestSubject, reasonTooSoon)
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
		a.broke(ctx, p.ChatID, loc, models.ThreadWatch, kindLaptopRest, "Не удалось написать об отдыхе за ноутбуком", err.Error())
		return
	}
	if iv == nil {
		return
	}
	a.rememberNudge(ctx, key, localDate, iv.ID, now)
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

func (a *App) rememberNudge(ctx context.Context, key, localDate string, intervention uuid.UUID, now time.Time) {
	b, err := json.Marshal(nudge{Date: localDate, At: now, Intervention: intervention})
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
