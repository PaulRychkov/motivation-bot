package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	deviceEventsInsertBatch = 200
	nightSettled            = 48 * time.Hour
)

type phoneCoverage struct {
	DeviceID string    `json:"device_id"`
	To       time.Time `json:"to"`
}

func (a *App) storeActivityEvents(ctx context.Context, env cloudevents.Envelope) (models.IngestResult, error) {
	batch, err := logic.ParseActivityBatch(env.Data, env.Source, env.Subject)
	if err != nil {
		return models.IngestResult{}, fmt.Errorf("%w: %v", models.ErrInvalid, err)
	}
	result := models.IngestResult{Status: models.IngestStored, Received: batch.Received, Skipped: batch.Skipped}
	if len(batch.Events) > 0 {
		err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			events, err := replaceHealthRecords(tx, batch)
			if err != nil {
				return err
			}
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&events, deviceEventsInsertBatch)
			if res.Error != nil {
				return res.Error
			}
			result.Stored = int(res.RowsAffected)
			return nil
		})
		if err != nil {
			return models.IngestResult{}, fmt.Errorf("%w: сохранение событий телефона: %v", models.ErrUnavailable, err)
		}
	}
	result.Duplicates = len(batch.Events) - result.Stored
	if slices.ContainsFunc(batch.Events, func(ev models.DeviceEvent) bool { return ev.Kind == logic.PhoneBody }) {
		a.bodyCurrent.Store(false)
	}
	a.notePhoneCoverage(ctx, batch)
	a.decide(ctx, decision{
		ChatID: batch.ChatID, Thread: models.ThreadData, Kind: kindPhoneEvents, Title: "Телефон прислал события", Status: models.RunDone,
		Tally: []tally{{Label: "принято", Count: result.Stored}, {Label: "повторов", Count: result.Duplicates}, {Label: "пропущено", Count: result.Skipped}},
	})
	a.Log.Info("события телефона сохранены",
		zap.Int64("chat_id", batch.ChatID), zap.String("device_id", batch.DeviceID),
		zap.Int("received", result.Received), zap.Int("stored", result.Stored),
		zap.Int("duplicates", result.Duplicates), zap.Int("skipped", result.Skipped))
	return result, nil
}

func replaceHealthRecords(tx *gorm.DB, batch logic.ActivityBatch) ([]models.DeviceEvent, error) {
	events := logic.LatestHealth(batch.Events)
	records, slots := map[string]int{}, map[logic.HealthSlot]int{}
	var since time.Time
	for i, ev := range events {
		if !logic.IsHealthKind(ev.Kind) {
			continue
		}
		slots[logic.SlotOf(ev)] = i
		if id := logic.HealthRecordID(ev); id != "" {
			records[ev.Kind+"|"+id] = i
		}
		if since.IsZero() || ev.OccurredAt.Before(since) {
			since = ev.OccurredAt
		}
	}
	if len(slots) == 0 {
		return events, nil
	}
	var existing []models.DeviceEvent
	if err := tx.Where("chat_id = ? AND device_id = ? AND kind IN ? AND occurred_at >= ?",
		batch.ChatID, batch.DeviceID, logic.HealthKinds, since.Add(-logic.HealthReplaceWindow)).
		Find(&existing).Error; err != nil {
		return nil, err
	}
	var stale []uuid.UUID
	firstSeen := map[int]time.Time{}
	for _, ev := range existing {
		i, rewritten := records[ev.Kind+"|"+logic.HealthRecordID(ev)]
		if !rewritten {
			i, rewritten = slots[logic.SlotOf(ev)]
			rewritten = rewritten && logic.Supersedes(events[i], ev)
		}
		if !rewritten {
			continue
		}
		stale = append(stale, ev.ID)
		if seen := logic.FirstSeen(ev); firstSeen[i].IsZero() || seen.Before(firstSeen[i]) {
			firstSeen[i] = seen
		}
		logic.KeepMeasured(&events[i], ev)
	}
	if len(stale) == 0 {
		return events, nil
	}
	for i, seen := range firstSeen {
		events[i] = logic.KeepFirstSeen(events[i], seen)
	}
	return events, tx.Where("id IN ?", stale).Delete(&models.DeviceEvent{}).Error
}

func (a *App) healthSessions(ctx context.Context, chatID int64, from, to time.Time) ([]logic.HealthSession, error) {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND kind IN ? AND occurred_at >= ? AND occurred_at < ?",
			chatID, []string{logic.PhoneSleep, logic.PhoneWorkout}, from.UTC(), to.UTC()).
		Order("occurred_at").
		Find(&events).Error; err != nil {
		return nil, fmt.Errorf("выборка сна и тренировок: %w", err)
	}
	return a.settleNights(ctx, chatID, logic.HealthSessions(events)), nil
}

func (a *App) settleNights(ctx context.Context, chatID int64, sessions []logic.HealthSession) []logic.HealthSession {
	now := time.Now().UTC()
	for i, s := range sessions {
		if !s.MaybeUnfinished() {
			continue
		}
		key := fmt.Sprintf("%d:%s:%d", chatID, s.RecordID, s.End.Unix())
		if known, ok := a.nightEnds.Load(key); ok {
			sessions[i] = known.(logic.HealthSession)
			continue
		}
		from, to := s.End.UTC(), s.End.Add(logic.LatestDayStart).UTC()
		signs := slices.Concat(a.phoneTouches(ctx, chatID, from, to), a.phoneUse(ctx, chatID, from, to), a.saidByUser(ctx, chatID, from, to))
		if s.SeenAfter(signs, now).Cut {
			signs = append(signs, a.laptopAwake(ctx, a.midnightOf(ctx, chatID, s.End), from, to)...)
		}
		sessions[i] = s.SeenAfter(signs, now)
		if now.Sub(s.End) > nightSettled {
			a.nightEnds.Store(key, sessions[i])
		}
	}
	return sessions
}

func (a *App) midnightOf(ctx context.Context, chatID int64, at time.Time) time.Time {
	loc := time.UTC
	if p, err := a.ProfileByChatID(ctx, chatID); err == nil {
		loc = a.location(p)
	}
	local := at.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func (a *App) healthArrived(ctx context.Context, chatID int64, since time.Time) []logic.HealthSession {
	sessions, err := a.healthSessions(ctx, chatID, since.Add(-logic.HealthReplaceWindow), time.Now().UTC())
	if err != nil {
		a.Log.Warn("что пришло с телефона за время молчания", zap.Error(err))
		return nil
	}
	return logic.ArrivedSince(sessions, since)
}

func phoneCoverageKey(chatID int64) string {
	return fmt.Sprintf("phone_coverage:%d", chatID)
}

func (a *App) notePhoneCoverage(ctx context.Context, batch logic.ActivityBatch) {
	covered := batch.CoveredUntil
	if covered.IsZero() {
		return
	}
	if now := time.Now().UTC(); covered.After(now) {
		covered = now
	}
	if current := a.phoneCoveredUntil(ctx, batch.ChatID); !covered.After(current) {
		return
	}
	value, err := json.Marshal(phoneCoverage{DeviceID: batch.DeviceID, To: covered})
	if err != nil {
		return
	}
	if err := a.UpsertNote(ctx, phoneCoverageKey(batch.ChatID), value, nil); err != nil {
		a.Log.Warn("не удалось сохранить покрытие данных телефона", zap.Error(err))
	}
}

func (a *App) phoneCoveredUntil(ctx context.Context, chatID int64) time.Time {
	var note models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key = ?", phoneCoverageKey(chatID)).First(&note).Error; err != nil {
		return time.Time{}
	}
	var cov phoneCoverage
	if json.Unmarshal(note.Value, &cov) != nil {
		return time.Time{}
	}
	return cov.To
}

func (a *App) PhoneTimeline(ctx context.Context, chatID int64, date string) (logic.PhoneTimeline, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return logic.PhoneTimeline{}, fmt.Errorf("таймзона профиля %q: %w", p.Timezone, err)
	}
	now := time.Now().UTC()
	if date == "" {
		date = logic.LocalDate(now, loc)
	}
	from, end, err := logic.LocalDayBoundsUTC(loc, date)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	to := end
	if now.Before(to) {
		to = now
	}
	timeline, err := a.phoneTimeline(ctx, chatID, from, to, loc)
	if err != nil {
		return logic.PhoneTimeline{}, err
	}
	timeline.Date = date
	timeline.Timezone = p.Timezone
	return timeline, nil
}

func (a *App) phoneTimeline(ctx context.Context, chatID int64, from, to time.Time, loc *time.Location) (logic.PhoneTimeline, error) {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND occurred_at >= ? AND occurred_at < ?",
			chatID, from.Add(-logic.PhoneTimelineMargin).UTC(), to.Add(logic.PhoneTimelineMargin).UTC()).
		Order("occurred_at").
		Find(&events).Error; err != nil {
		return logic.PhoneTimeline{}, fmt.Errorf("выборка событий телефона: %w", err)
	}
	opts := logic.TimelineOptions{
		OpenCap:      time.Duration(a.Cfg.PhoneOpenIntervalMin) * time.Minute,
		CoveredUntil: a.phoneCoveredUntil(ctx, chatID),
		Location:     loc,
	}
	return logic.BuildPhoneTimeline(events, from, to, opts), nil
}
