package app

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const bandRecordsScanned = 40

func (a *App) toldWorkouts(ctx context.Context, date string) []logic.ToldWorkout {
	if a.Tasks == nil {
		return nil
	}
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, date, date)
	if err != nil {
		a.Log.Warn("записанные со слов тренировки недоступны", zap.String("date", date), zap.Error(err))
		return nil
	}
	var out []logic.ToldWorkout
	for _, r := range records {
		w, err := decodeWorkout(r)
		if err != nil || r.Date != date {
			continue
		}
		skipped := w.Status == tasksclient.WorkoutSkipped
		if !skipped && w.Status != tasksclient.WorkoutConfirmed && len(w.Groups) == 0 {
			continue
		}
		told := logic.ToldWorkout{Title: w.Title, Start: w.StartedAt, End: w.EndedAt, Skipped: skipped}
		for _, g := range w.Groups {
			if !g.Skipped {
				told.Groups = append(told.Groups, g.Name)
			}
		}
		out = append(out, told)
	}
	return out
}

func (a *App) bandKnownUntil(ctx context.Context, chatID int64, loc *time.Location) *time.Time {
	var events []models.DeviceEvent
	if err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND kind IN ?", chatID, []string{logic.PhoneSleep, logic.PhoneWorkout}).
		Order("occurred_at DESC").Limit(bandRecordsScanned).Find(&events).Error; err != nil {
		a.Log.Warn("до какого времени известен браслет", zap.Error(err))
		return nil
	}
	var latest time.Time
	sessions := logic.HealthSessions(events)
	if st := a.phoneHeartbeat(ctx, chatID); st != nil {
		latest = st.Heartbeat.BandHandedOver(sessions, loc)
	}
	for _, s := range sessions {
		if s.End.After(latest) {
			latest = s.End
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}
