package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	brandKcalAtMost   = 900
	brandKeyAtMost    = 200
	brandGramsAtMost  = 20000
	brandPiecesAtMost = 5000
)

func (a *App) BrandFood(ctx context.Context, key string) (models.BrandFood, bool, error) {
	var found []models.BrandFood
	if err := a.DB.WithContext(ctx).Where("key = ?", key).Limit(1).Find(&found).Error; err != nil {
		return models.BrandFood{}, false, fmt.Errorf("продукт бренда: %w", err)
	}
	if len(found) == 0 {
		return models.BrandFood{}, false, nil
	}
	return found[0], true, nil
}

func (a *App) SaveBrandFood(ctx context.Context, in models.BrandFood) (models.BrandFood, error) {
	in.Key = strings.TrimSpace(in.Key)
	if err := checkBrandFood(in); err != nil {
		return models.BrandFood{}, err
	}
	if in.Sources == nil {
		in.Sources = datatypes.JSONSlice[string]{}
	}
	if in.FoundAt.IsZero() {
		in.FoundAt = time.Now()
	}
	in.FoundAt = in.FoundAt.UTC()
	err := a.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		UpdateAll: true,
	}).Create(&in).Error
	if err != nil {
		return models.BrandFood{}, fmt.Errorf("сохранение продукта бренда: %w", err)
	}
	return in, nil
}

func checkBrandFood(in models.BrandFood) error {
	if in.Key == "" || len([]rune(in.Key)) > brandKeyAtMost {
		return fmt.Errorf("%w: ключ продукта бренда пуст или слишком длинный", models.ErrInvalid)
	}
	figures := []float64{in.Kcal, in.Protein, in.Fat, in.Carbs, in.Fiber, in.Alcohol, in.PackGrams, in.PieceGrams, float64(in.Pieces)}
	for _, v := range figures {
		if v < 0 {
			return fmt.Errorf("%w: отрицательное число у продукта бренда", models.ErrInvalid)
		}
	}
	if in.Kcal > brandKcalAtMost || in.PackGrams > brandGramsAtMost || in.PieceGrams > brandGramsAtMost || in.Pieces > brandPiecesAtMost {
		return fmt.Errorf("%w: число у продукта бренда вне допустимых пределов", models.ErrInvalid)
	}
	if !in.Missing && in.Source == "" {
		return fmt.Errorf("%w: у найденного продукта бренда нет источника", models.ErrInvalid)
	}
	return nil
}
