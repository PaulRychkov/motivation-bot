package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const spoiledGrams = 93

func (s *Stack) estimate(ctx context.Context) (models.MealEstimate, portion.Estimate, error) {
	var row models.MealEstimate
	var est portion.Estimate
	if err := s.coreDB.WithContext(ctx).Where("chat_id = ?", s.chatID).Order("updated_at DESC").First(&row).Error; err != nil {
		return row, est, fmt.Errorf("оценки еды нет: %w", err)
	}
	return row, est, json.Unmarshal(row.State, &est)
}

func named(est portion.Estimate, word string) int {
	for i, it := range est.Items {
		if strings.Contains(strings.ToLower(it.Name), word) {
			return i
		}
	}
	return -1
}

func spoil(word string) func(context.Context, *Stack) error {
	return func(ctx context.Context, s *Stack) error {
		row, est, err := s.estimate(ctx)
		if err != nil {
			return err
		}
		i := named(est, word)
		if i < 0 {
			return fmt.Errorf("«%s» не записано", word)
		}
		wrong := models.MealRevise{Items: []models.MealReviseItem{{Name: est.Items[i].Name, Grams: spoiledGrams}}}
		if _, err := s.coreCli.ReviseMeal(ctx, s.chatID, wrong); err != nil {
			return err
		}
		history := est.History
		if row, est, err = s.estimate(ctx); err != nil {
			return err
		}
		est.History, est.Items[i].Basis = history, fmt.Sprintf("как в прошлый раз, %d г", spoiledGrams)
		state, err := json.Marshal(est)
		if err != nil {
			return err
		}
		db := s.coreDB.WithContext(ctx)
		if err := db.Where("chat_id = ?", s.chatID).Delete(&models.FoodFactor{}).Error; err != nil {
			return err
		}
		return db.Model(&models.MealEstimate{}).Where("chat_id = ? AND record = ?", s.chatID, row.Record).UpdateColumn("state", string(state)).Error
	}
}

func grams(word string, low, high float64) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		_, est, err := s.estimate(ctx)
		if err != nil {
			return err
		}
		i := named(est, word)
		if i < 0 {
			return fmt.Errorf("«%s» пропало из записи", word)
		}
		if got := est.Items[i].Grams.Mid; got < low || got > high {
			return fmt.Errorf("%s: %.0f г, должно быть %.0f–%.0f", word, got, low, high)
		}
		return nil
	}
}

func spoiledRecord() Scenario {
	coffee := grams("капучино", 285, 330)
	return Scenario{Name: "запись расходится со словами: еда", Turns: []TurnSpec{
		{Say: "Сегодня съел\nКапучино 0.3\nЯблоко\nТарелка гречки\nПротеин 45 белка", Check: every(inWords, coffee)},
		{Say: "Ты снова врёшь", Before: spoil("капучино"), Check: every(inWords, coffee, grams("гречк", 100, 400)), ToolErrorsOK: true},
		{Say: "Сколько будет 12 умножить на 12?", Before: spoil("капучино"), Check: replyHas("144"), ToolErrorsOK: true},
		{Say: "Откуда столько калорий за сегодня?", Check: every(inWords, coffee), ToolErrorsOK: true},
	}}
}
