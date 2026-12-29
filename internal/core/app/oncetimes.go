package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const onceKeptFor = 48 * time.Hour

func oncePrefix(chatID int64) string {
	return fmt.Sprintf("times:%d:", chatID)
}

func (a *App) onceTimes(ctx context.Context, chatID int64, from string) ([]models.OnceTimes, error) {
	var notes []models.AgentNote
	if err := a.DB.WithContext(ctx).Where("key LIKE ?", oncePrefix(chatID)+"%").Order("key").Find(&notes).Error; err != nil {
		return nil, fmt.Errorf("разовые времена: %w", err)
	}
	var out []models.OnceTimes
	for _, n := range notes {
		day := models.OnceTimes{Date: strings.TrimPrefix(n.Key, oncePrefix(chatID))}
		if day.Date >= from && json.Unmarshal(n.Value, &day.Times) == nil {
			out = append(out, day)
		}
	}
	return out, nil
}

func (a *App) timesOf(ctx context.Context, chatID int64, date string) map[string]int {
	days, err := a.onceTimes(ctx, chatID, date)
	if err != nil {
		a.Log.Warn("разовые времена недоступны", zap.Error(err))
		return nil
	}
	if len(days) > 0 && days[0].Date == date {
		return days[0].Times
	}
	return nil
}

func (a *App) onDay(ctx context.Context, p models.ChatProfile, date string) models.ChatProfile {
	return logic.OnDay(p, a.timesOf(ctx, p.ChatID, date))
}

func (a *App) SetOnce(ctx context.Context, chatID int64, in models.OnceRequest) (models.OnceTimes, error) {
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.OnceTimes{}, err
	}
	loc := a.location(p)
	day, err := time.ParseInLocation("2006-01-02", in.Date, loc)
	if err != nil || in.Date < logic.LocalDate(time.Now(), loc) {
		return models.OnceTimes{}, fmt.Errorf("%w: дата разового времени %q должна быть не раньше сегодня", models.ErrInvalid, in.Date)
	}
	out := models.OnceTimes{Date: in.Date, Times: maps.Clone(a.timesOf(ctx, chatID, in.Date))}
	if out.Times == nil {
		out.Times = map[string]int{}
	}
	for topic, minute := range in.Times {
		switch {
		case !logic.ShiftableTopic(topic):
			return models.OnceTimes{}, fmt.Errorf("%w: на одну дату переносятся только утренний план, вечерний итог и отчёт о дне, а не %q", models.ErrInvalid, topic)
		case minute == nil:
			delete(out.Times, topic)
		case *minute < 0 || *minute > 1439:
			return models.OnceTimes{}, fmt.Errorf("%w: время %d вне суток", models.ErrInvalid, *minute)
		default:
			out.Times[topic] = *minute
		}
	}
	key := oncePrefix(chatID) + in.Date
	if len(out.Times) == 0 {
		err = a.DB.WithContext(ctx).Where("key = ?", key).Delete(&models.AgentNote{}).Error
	} else {
		expires := day.Add(onceKeptFor).UTC()
		err = upsertNote(a.DB.WithContext(ctx), key, out.Times, &expires)
	}
	return out, err
}
