package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	dishesOffered = 24
	sourceBot     = "бот"
)

func mealSubject(record string) string { return forms.KindMeal + ":" + record }

func mealKindAt(at time.Time) string {
	switch hour := at.Hour(); {
	case hour >= 4 && hour < 11:
		return "breakfast"
	case hour >= 11 && hour < 16:
		return "lunch"
	case hour >= 16 && hour < 23:
		return "dinner"
	}
	return "snack"
}

func (a *App) reportedMeal(ctx context.Context, p models.ChatProfile, in models.MealReport) (*forms.Meal, error) {
	loc, now := a.location(p), time.Now().UTC()
	at := now
	if in.At != nil {
		at = in.At.UTC()
	}
	if at.After(now.Add(time.Hour)) {
		return nil, fmt.Errorf("%w: еда в будущем", models.ErrInvalid)
	}
	for _, it := range in.Items {
		if strings.TrimSpace(it.Name) == "" {
			return nil, fmt.Errorf("%w: у каждого продукта нужен name", models.ErrInvalid)
		}
	}
	f := &forms.Meal{Record: in.Record, Kind: in.Kind, Title: strings.TrimSpace(in.Title), Note: strings.TrimSpace(in.Note), Source: sourceBot}
	if f.Record == "" {
		f.Record = newRecordID(p.ChatID, in.Token)
	} else {
		was, kept, err := a.keptMeal(ctx, f.Record)
		if err != nil {
			return nil, err
		}
		if in.At == nil && kept.At != nil {
			at = kept.At.UTC()
		}
		f.Kind, f.Title, f.Photo = firstOf(f.Kind, was.Kind), firstOf(f.Title, was.Title), was.Photo
		for _, it := range was.Items {
			f.Items = append(f.Items, forms.Item(it))
		}
	}
	f.Date, f.At, f.Clock = a.dayAt(ctx, p.ChatID, loc, at, now).Date, at.Format(time.RFC3339), at.In(loc).Format("15:04")
	if f.Kind == "" {
		f.Kind = mealKindAt(at.In(loc))
	}
	if len(in.Items) == 0 && len(f.Items) > 0 {
		f.Show()
		return f, a.saveMeal(ctx, f)
	}
	f.Items = nil
	if len(in.Items) == 0 {
		dishes, err := a.frequentDishes(ctx)
		if err != nil {
			return nil, err
		}
		f.Offer(dishes)
		return f, nil
	}
	est, err := a.estimator(ctx, p.ChatID, f.Record)
	if err != nil {
		return nil, err
	}
	res := est.Estimate(ctx, linesOf(in.Items))
	for _, failure := range res.SearchErrors {
		a.Log.Warn("поиск продукта", zap.Error(failure))
	}
	f.Items = mealItems(res.Items)
	if f.Title == "" {
		f.Title = itemNames(f.Items)
	}
	if in.Photo != "" {
		f.Photo = a.photoPreview(ctx, in.Photo)
	}
	f.Show()
	if err := a.saveMeal(ctx, f); err != nil {
		return nil, err
	}
	if err := a.storeEstimate(ctx, a.DB, p.ChatID, f, portion.NewEstimate(res.Items)); err != nil {
		return nil, err
	}
	if in.Record != "" {
		if err := a.refitFactors(ctx, a.DB, p.ChatID); err != nil {
			a.Log.Warn("поправки порций", zap.Error(err))
		}
	}
	return f, nil
}

func (a *App) keptMeal(ctx context.Context, record string) (tasksclient.Meal, tasksclient.Record, error) {
	var meal tasksclient.Meal
	kept, err := a.Tasks.Record(ctx, tasksclient.RecordMeal, record)
	if err != nil {
		return meal, kept, err
	}
	if err := json.Unmarshal(kept.Data, &meal); err != nil {
		return meal, kept, fmt.Errorf("еда %s: %w", record, err)
	}
	return meal, kept, nil
}

func (a *App) takeKept(ctx context.Context, f *forms.Meal) error {
	meal, kept, err := a.keptMeal(ctx, f.Record)
	if err != nil {
		return err
	}
	f.Title, f.Kind, f.Items = meal.Title, meal.Kind, nil
	for _, it := range meal.Items {
		f.Items = append(f.Items, forms.Item(it))
	}
	if kept.At != nil {
		f.At = kept.At.UTC().Format(time.RFC3339)
	}
	return nil
}

func linesOf(items []models.MealItem) []portion.Line {
	out := make([]portion.Line, 0, len(items))
	for _, it := range items {
		out = append(out, portion.Line{
			Name: strings.TrimSpace(it.Name), Amount: it.Amount, Grams: it.Grams, Count: it.Count, Group: it.Group, State: it.State,
			Flags: it.Flags, Per100: portion.Nutrients(it.Per100), Guess: it.Guess, GuessLow: it.GuessLow, GuessHigh: it.GuessHigh,
			Query: strings.TrimSpace(it.Food),
		})
	}
	return out
}

func itemNames(items []forms.Item) string {
	names := make([]string, 0, len(items))
	for _, it := range items[:min(len(items), 3)] {
		names = append(names, it.Name)
	}
	return strings.Join(names, ", ")
}

func (a *App) frequentDishes(ctx context.Context) ([]forms.Dish, error) {
	dishes, err := a.Tasks.Dishes(ctx, "frequent", dishesOffered)
	if err != nil {
		return nil, err
	}
	out := make([]forms.Dish, 0, len(dishes))
	for _, d := range dishes {
		dish := forms.Dish{Title: d.Title, Kcal: d.Total["kcal"], Photo: d.Photo}
		for _, it := range d.Items {
			dish.Items = append(dish.Items, forms.Item(it))
		}
		out = append(out, dish)
	}
	return out, nil
}

func (a *App) saveMeal(ctx context.Context, f *forms.Meal) error {
	if f.Gone() {
		return a.Tasks.DeleteRecord(ctx, tasksclient.RecordMeal, f.Record)
	}
	at, err := time.Parse(time.RFC3339, f.At)
	if err != nil {
		return fmt.Errorf("время еды: %w", err)
	}
	data := tasksclient.Meal{Title: f.Title, Kind: f.Kind, Photo: f.Photo, Source: f.Source, Note: f.Note}
	for _, it := range f.Items {
		data.Items = append(data.Items, tasksclient.FoodItem(it))
	}
	if f.Confirmed {
		data.Verdict = &tasksclient.PortionVerdict{Value: forms.VerdictRight, At: time.Now().UTC()}
	}
	if _, err = a.Tasks.SaveRecord(ctx, tasksclient.RecordMeal, f.Record, tasksclient.RecordInput{Date: f.Date, At: &at, Data: data}); err != nil {
		return err
	}
	f.Day = a.dayFood(ctx, f.Date)
	return nil
}

func (a *App) photoPreview(ctx context.Context, id string) string {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ""
	}
	file, err := a.Attachment(ctx, parsed)
	if err != nil {
		a.Log.Warn("фото еды", zap.Error(err))
		return ""
	}
	preview, err := logic.PhotoPreview(file.Body)
	if err != nil {
		a.Log.Warn("уменьшение фото еды", zap.Error(err))
		return ""
	}
	return preview
}
