package app

import (
	"context"
	"encoding/json"
	"time"

	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (a *App) keptPlan(ctx context.Context, chatID int64, date string) logic.PlannedDay {
	var kept []models.DayPlan
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND date = ?", chatID, date).Limit(1).Find(&kept).Error; err != nil {
		a.Log.Warn("план помидоров на день не прочитан", zap.String("date", date), zap.Error(err))
		return nil
	}
	if len(kept) == 0 {
		return nil
	}
	var plan logic.PlannedDay
	if err := json.Unmarshal(kept[0].Tasks, &plan); err != nil {
		a.Log.Warn("план помидоров на день не разобран", zap.String("date", date), zap.Error(err))
		return nil
	}
	return plan
}

func (a *App) dayPlan(ctx context.Context, chatID int64, date string, seen *models.PomodoroSummary) logic.PlannedDay {
	kept, fresh := a.keptPlan(ctx, chatID, date), logic.PlannedFrom(seen)
	if fresh.Slots() <= kept.Slots() {
		return kept
	}
	raw, err := json.Marshal(fresh)
	if err != nil {
		a.Log.Warn("план помидоров на день не записан", zap.String("date", date), zap.Error(err))
		return fresh
	}
	if err := a.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}, {Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"slots", "tasks", "updated_at"}),
		Where:     clause.Where{Exprs: []clause.Expression{gorm.Expr("day_plans.slots < excluded.slots")}},
	}).Create(&models.DayPlan{ChatID: chatID, Date: date, Slots: fresh.Slots(), Tasks: datatypes.JSON(raw), UpdatedAt: time.Now().UTC()}).Error; err != nil {
		a.Log.Warn("план помидоров на день не сохранён", zap.String("date", date), zap.Error(err))
	}
	return fresh
}

func plannedSlots(plan logic.PlannedDay, tasks []models.DayTask, tasksKnown bool) int {
	if tasksKnown {
		plan = plan.StillDue(tasks)
	}
	return plan.Slots()
}
