package app

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const eventMealVerdict = "meal.verdict"

func (a *App) mealJudgedInTasks(ctx context.Context, payload map[string]any) error {
	meal, _ := payload["meal_id"].(string)
	verdict, _ := payload["verdict"].(string)
	var row models.Form
	err := a.DB.WithContext(ctx).
		Where("kind = ? AND subject = ? AND status <> ?", forms.KindMeal, mealSubject(meal), models.FormCancelled).
		Order("updated_at DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		a.Log.Info("оценка порций еды, которую записал не бот", zap.String("meal", meal))
		return nil
	}
	if err != nil {
		return fmt.Errorf("запись о еде: %w", err)
	}
	_, err = a.ReviseMeal(ctx, row.ChatID, models.MealRevise{Meal: meal, Verdict: verdict})
	if errors.Is(err, models.ErrInvalid) {
		a.Log.Warn("оценка порций не применена", zap.String("meal", meal), zap.Error(err))
		return nil
	}
	return err
}
