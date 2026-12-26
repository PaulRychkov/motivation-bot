package scenario

import (
	"context"
	"fmt"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const eveningMeal = "Сегодня\n\nКапучино 0.3\n\nХардис маленький залапенио бургер маленткач картошка 2 стрипса кетчуп\n\nПротеин 45 белка\n\nСтакан сока 100% мультифрукт"

func answeredAfter(wait time.Duration) func(context.Context, *Stack) error {
	return func(_ context.Context, s *Stack) error {
		s.svc.Now = func() time.Time { return time.Now().Add(wait) }
		return nil
	}
}

func onlyRecordOfToday(ctx context.Context, s *Stack, _ Turn) error {
	var rows []models.MealEstimate
	if err := s.coreDB.WithContext(ctx).Where("chat_id = ?", s.chatID).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].Date != s.Today() {
		dates := make([]string, len(rows))
		for i, row := range rows {
			dates[i] = row.Date
		}
		return fmt.Errorf("записи за %v, должна быть одна за %s", dates, s.Today())
	}
	return nil
}

func proteinShare(word string, low, high float64) func(context.Context, *Stack, Turn) error {
	return func(ctx context.Context, s *Stack, _ Turn) error {
		_, est, err := s.estimate(ctx)
		if err != nil {
			return err
		}
		i := named(est, word)
		if i < 0 {
			return fmt.Errorf("«%s» пропало из записи", word)
		}
		if got := est.Items[i].Per100[portion.Protein]; got < low || got > high {
			return fmt.Errorf("%s: белка %.1f г на 100 г (%s), должно быть %.0f–%.0f", word, got, est.Items[i].Origin, low, high)
		}
		return nil
	}
}

func answeredNextDay() Scenario {
	right := every(inWords, onlyRecordOfToday, grams("капучино", 285, 330), grams("сок", 170, 270), grams("карто", 70, 130), grams("бургер", 120, 280), proteinShare("бургер", 8, 20), proteinShare("карто", 2, 5))
	return Scenario{Name: "ответ на следующий день: еда", Turns: []TurnSpec{
		{Say: eveningMeal, Before: answeredAfter(24 * time.Hour), Check: right, ToolErrorsOK: true},
		{Say: eveningMeal, Check: right, ToolErrorsOK: true},
	}}
}
