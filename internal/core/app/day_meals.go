package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func (a *App) mealsBeside(ctx context.Context, date, record string) ([]models.DayMeal, error) {
	kept, err := a.Tasks.Records(ctx, tasksclient.RecordMeal, date, date)
	if err != nil {
		return nil, fmt.Errorf("еда за %s: %w", date, err)
	}
	var out []models.DayMeal
	for _, r := range kept {
		if r.ID == record || r.Date != date {
			continue
		}
		meal, err := models.DayMealOf(r)
		if err != nil {
			a.Log.Warn("запись о еде не читается", zap.Error(err))
			continue
		}
		if len(meal.Lines) > 0 {
			out = append(out, meal)
		}
	}
	slices.SortStableFunc(out, func(x, y models.DayMeal) int { return momentOf(x).Compare(momentOf(y)) })
	return out, nil
}

func momentOf(meal models.DayMeal) time.Time {
	if meal.At == nil {
		return time.Time{}
	}
	return *meal.At
}

func (a *App) mealsBesideShown(ctx context.Context, date, record string) []models.DayMeal {
	beside, err := a.mealsBeside(ctx, date, record)
	if err != nil {
		a.Log.Warn("остальная еда дня", zap.Error(err))
	}
	return beside
}

func (a *App) toldRecord(ctx context.Context, p models.ChatProfile, in models.MealReport, run string) (string, error) {
	if in.Record != "" || len(in.Items) == 0 {
		return in.Record, nil
	}
	moment, err := a.mealMoment(ctx, p, in, tasksclient.Record{})
	if err != nil {
		return "", err
	}
	return a.toldBefore(ctx, p.ChatID, mealTelling{run: run, kind: in.Kind, moment: moment, items: in.Items})
}

func runName(run *uuid.UUID) string {
	if run == nil {
		return ""
	}
	return run.String()
}

func (a *App) DraftMeal(ctx context.Context, chatID int64, in models.FormOpening) (models.MealDraft, error) {
	if in.Meal == nil {
		return models.MealDraft{}, fmt.Errorf("%w: нет еды", models.ErrInvalid)
	}
	report := *in.Meal
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.MealDraft{}, err
	}
	if report.Record, err = a.toldRecord(ctx, p, report, runName(in.RunID)); err != nil {
		return models.MealDraft{}, err
	}
	var kept tasksclient.Record
	if report.Record != "" {
		if _, kept, err = a.keptMeal(ctx, report.Record); err != nil {
			return models.MealDraft{}, err
		}
	}
	moment, err := a.mealMoment(ctx, p, report, kept)
	if err != nil {
		return models.MealDraft{}, err
	}
	beside, err := a.mealsBeside(ctx, moment.date, report.Record)
	if err != nil {
		return models.MealDraft{}, err
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return models.MealDraft{}, fmt.Errorf("таблицы порций: %w", err)
	}
	past := a.pastMeals(ctx, chatID, report.Record, moment.at)
	return models.MealDraft{Date: moment.date, Lines: draftLines(tables, past, report.Items), Beside: beside}, nil
}

func draftLines(tables *portion.Tables, past []pastMeal, items []models.MealItem) []models.MealLine {
	out := make([]models.MealLine, 0, len(items))
	for _, it := range items {
		name := strings.TrimSpace(it.Name)
		out = append(out, models.MealLine{
			Name: name, Brand: it.Brand, Said: it.Amount, Flags: it.Flags, Label: it.Label, Cafe: it.Cafe,
			Known: knownDish(past, portion.DishKey(tables, name)),
		})
	}
	return out
}
