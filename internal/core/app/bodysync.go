package app

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	workoutsSynced = 3 * 24 * time.Hour
	workoutsReach  = 30 * 24 * time.Hour
	surveyWithin   = 12 * time.Hour
	surveySettles  = 3 * time.Minute
)

type measuredWorkout struct {
	start, end time.Time
	measured   logic.Measured
	record     tasksclient.Record
}

var loadTypes = map[string]string{
	"strength_training": typeStrength, "weightlifting": typeStrength, "calisthenics": typeStrength, "boot_camp": typeStrength,
	"yoga": "mobility", "pilates": "mobility", "stretching": "mobility",
	"boxing": "sport", "martial_arts": "sport", "dancing": "other", "other": "other", "exercise_class": "other",
}

func loadType(exercise string) string {
	if t, ok := loadTypes[exercise]; ok {
		return t
	}
	return "cardio"
}

func measuredID(chatID int64, recordID string) uuid.UUID {
	if id, err := uuid.Parse(recordID); err == nil {
		return id
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, fmt.Appendf(nil, "workout:%d:%s", chatID, recordID))
}

func (a *App) syncWorkouts(ctx context.Context, p models.ChatProfile, loc *time.Location, now time.Time) {
	sessions, err := a.healthSessions(ctx, p.ChatID, now.Add(-workoutsReach), now)
	if err != nil {
		a.Log.Warn("тренировки браслета", zap.Error(err))
		return
	}
	workouts := freshWorkouts(logic.Workouts(sessions, now.Add(-workoutsReach), now), now.Add(-workoutsSynced))
	if len(workouts) == 0 {
		return
	}
	features, err := a.Tasks.Features(ctx)
	if err != nil {
		a.Log.Warn("разделы приложения задач недоступны", zap.Error(err))
		return
	}
	if !features[featureSport] {
		return
	}
	for _, s := range workouts {
		id := measuredID(p.ChatID, s.RecordID)
		record, fresh, err := a.measure(ctx, id, s, logic.LocalDate(s.Start, loc))
		if err != nil {
			a.Log.Warn("тренировка не записана в историю", zap.Error(err))
			a.broke(ctx, p.ChatID, loc, models.ThreadBody, kindWorkoutSync, "Не записал тренировку с браслета "+workoutWhen(logic.LocalDate(s.Start, loc), tasksclient.Workout{StartedAt: &s.Start, EndedAt: &s.End}, loc), err.Error())
			continue
		}
		if fresh {
			a.recordOnChange(ctx, p.ChatID, models.ThreadBody, "workout:"+id.String(), "Тренировка "+workoutWhen(logic.LocalDate(s.Start, loc), tasksclient.Workout{StartedAt: &s.Start, EndedAt: &s.End}, loc), models.RunDone,
				fmt.Sprintf("Пришла с браслета (%s, %s), записана в историю тренировок", logic.ExerciseTitle(s.Exercise), s.Source))
		}
		if !features[featureSurvey] || now.Sub(s.End) > surveyWithin || now.Sub(s.End) < surveySettles ||
			a.writeHold(ctx, p, loc, now, logic.TopicWorkoutSurvey) != "" {
			continue
		}
		a.surveyWorkout(ctx, p, loc, record)
	}
}

func freshWorkouts(workouts []logic.HealthSession, since time.Time) []logic.HealthSession {
	return slices.DeleteFunc(slices.Clone(workouts), func(s logic.HealthSession) bool { return s.Start.Before(since) && s.Seen.Before(since) })
}

func (a *App) measure(ctx context.Context, id uuid.UUID, s logic.HealthSession, date string) (tasksclient.Record, bool, error) {
	a.measuredMu.Lock()
	kept, known := a.measured[id]
	a.measuredMu.Unlock()
	if known && kept.end.Equal(s.End) && kept.start.Equal(s.Start) && kept.measured == s.Measured {
		return kept.record, false, nil
	}
	before, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, date, date)
	if err != nil {
		return tasksclient.Record{}, false, err
	}
	end := s.End
	record, err := a.Tasks.Measure(ctx, tasksclient.MeasuredWorkout{
		ID: id.String(), Type: loadType(s.Exercise), StartedAt: s.Start, EndedAt: &end, Source: s.Source,
		Calories: s.Measured.Calories(), AvgHeartRate: s.Measured.HeartAvg, MaxHeartRate: s.Measured.HeartMax,
	})
	if err != nil {
		return record, false, err
	}
	a.measuredMu.Lock()
	a.measured[id] = measuredWorkout{start: s.Start, end: s.End, measured: s.Measured, record: record}
	a.measuredMu.Unlock()
	return record, !sameTimes(before, record), nil
}

func sameTimes(before []tasksclient.Record, now tasksclient.Record) bool {
	fresh, err := decodeWorkout(now)
	if err != nil {
		return false
	}
	for _, r := range before {
		kept, err := decodeWorkout(r)
		if r.ID == now.ID && err == nil {
			return sameMoment(kept.StartedAt, fresh.StartedAt) && sameMoment(kept.EndedAt, fresh.EndedAt)
		}
	}
	return false
}

func sameMoment(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func toldAlready(records []tasksclient.Record) bool {
	return slices.ContainsFunc(records, func(r tasksclient.Record) bool {
		w, err := decodeWorkout(r)
		return err == nil && (len(w.Groups) > 0 || w.Status == tasksclient.WorkoutSkipped)
	})
}

func (a *App) surveyWorkout(ctx context.Context, p models.ChatProfile, loc *time.Location, record tasksclient.Record) {
	_, asked, err := a.formBySubject(ctx, p.ChatID, forms.KindWorkout, workoutSubject(record.ID))
	if err != nil || asked {
		return
	}
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, record.Date, record.Date)
	if err != nil {
		return
	}
	if toldAlready(records) {
		return
	}
	for _, r := range records {
		if r.ID != record.ID {
			continue
		}
		w, err := decodeWorkout(r)
		if err != nil || len(w.Groups) > 0 || w.Status == tasksclient.WorkoutSkipped || w.Type != typeStrength {
			return
		}
		form, err := a.workoutForm(ctx, loc, r.Date, r.ID, w, nil)
		if err != nil {
			a.Log.Warn("опрос о тренировке", zap.Error(err))
			return
		}
		form.Open()
		if _, err := a.openForm(ctx, p, formRequest{Kind: forms.KindWorkout, Subject: workoutSubject(r.ID), Form: form, Origin: models.OriginBackground}); err != nil {
			a.Log.Warn("опрос о тренировке не отправлен", zap.Error(err))
			a.broke(ctx, p.ChatID, loc, models.ThreadBody, kindSurvey, "Не смог спросить о тренировке "+form.When, err.Error())
			return
		}
		a.record(ctx, p.ChatID, models.ThreadBody, kindSurvey, "Опрос о тренировке "+form.When, models.RunDone, "Форма с группами по программе показана: "+form.Title)
	}
}
