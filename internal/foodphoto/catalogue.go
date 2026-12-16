package foodphoto

import (
	"context"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type Catalogue struct{ Tasks *tasksclient.Client }

func (c Catalogue) Search(ctx context.Context, query string, limit int) ([]portion.Food, error) {
	found, err := c.Tasks.Foods(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]portion.Food, 0, len(found))
	for _, f := range found {
		food := portion.Food{ID: f.ID, Name: f.Name, English: f.English, Per100: portion.Nutrients(f.Per100), Match: f.Match}
		for _, p := range f.Portions {
			food.Portions = append(food.Portions, portion.FoodPortion{Name: p.Name, Grams: p.Grams})
		}
		out = append(out, food)
	}
	return out, nil
}
