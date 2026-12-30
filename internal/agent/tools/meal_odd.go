package tools

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	oddSpanDays = 45
	oddTimes    = 1.7
	oddKcal     = 40
	alikeSpread = 0.3
	alikeShare  = 2.0 / 3
	alikeLeast  = 2
	oddFood     = "похоже на ошибку записи: в других записях этой еды около %.0f ккал на 100 г, а здесь %.0f. Скажи ему об этом и предложи исправить, выводов по этой строке не делай"
)

func markOdd(meals, around []models.DayMeal) error {
	tables, err := portion.DefaultTables()
	if err != nil {
		return err
	}
	usual := map[string][]float64{}
	for _, meal := range around {
		for _, l := range meal.Lines {
			if dish := portion.DishKey(tables, l.Name); dish != "" && l.Grams > 0 {
				usual[dish] = append(usual[dish], l.Kcal/l.Grams*100)
			}
		}
	}
	for _, meal := range meals {
		for i, l := range meal.Lines {
			if l.Grams <= 0 {
				continue
			}
			here := l.Kcal / l.Grams * 100
			typical, known := typicalOf(usual[portion.DishKey(tables, l.Name)], here)
			if !known || math.Abs(here-typical)*l.Grams/100 < oddKcal || here*oddTimes >= typical && here <= typical*oddTimes {
				continue
			}
			meal.Lines[i].Basis = strings.TrimPrefix(l.Basis+"; "+fmt.Sprintf(oddFood, typical, here), "; ")
		}
	}
	return nil
}

func typicalOf(all []float64, own float64) (float64, bool) {
	others := slices.Clone(all)
	if at := slices.Index(others, own); at >= 0 {
		others = slices.Delete(others, at, at+1)
	}
	if len(others) < alikeLeast {
		return 0, false
	}
	slices.Sort(others)
	middle := others[len(others)/2]
	alike := 0
	for _, v := range others {
		if math.Abs(v-middle) <= alikeSpread*middle {
			alike++
		}
	}
	return middle, alike >= alikeLeast && float64(alike) >= alikeShare*float64(len(others))
}
