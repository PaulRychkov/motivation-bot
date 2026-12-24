package models

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	mealNumberLength = 8
	mealNamesShown   = 3
)

type DayMeal struct {
	Record string     `json:"record"`
	Number string     `json:"number"`
	Title  string     `json:"title"`
	At     *time.Time `json:"at,omitempty"`
	Lines  []MealLine `json:"lines"`
}

type MealDraft struct {
	Date   string     `json:"date"`
	Lines  []MealLine `json:"lines"`
	Beside []DayMeal  `json:"beside,omitempty"`
}

func (e OpenEstimate) Draft() MealDraft {
	return MealDraft{Date: e.Date, Lines: e.Lines, Beside: e.Beside}
}

func MealNumber(record string) string { return record[:min(len(record), mealNumberLength)] }

func DayMealOf(record tasksclient.Record) (DayMeal, error) {
	var meal tasksclient.Meal
	if err := json.Unmarshal(record.Data, &meal); err != nil {
		return DayMeal{}, fmt.Errorf("запись о еде %s: %w", record.ID, err)
	}
	out := DayMeal{Record: record.ID, Number: MealNumber(record.ID), Title: strings.TrimSpace(meal.Title), At: record.At}
	names := make([]string, 0, len(meal.Items))
	for _, it := range meal.Items {
		names = append(names, it.Name)
		out.Lines = append(out.Lines, MealLine{
			Name: it.Name, Grams: math.Round(it.Grams), Kcal: math.Round(it.Nutrients["kcal"]), Protein: math.Round(it.Nutrients["protein"]),
			Fat: math.Round(it.Nutrients["fat"]), Carbs: math.Round(it.Nutrients["carbs"]), Basis: it.Basis,
		})
	}
	if out.Title == "" {
		out.Title = strings.Join(names[:min(len(names), mealNamesShown)], ", ")
	}
	return out, nil
}
