package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	dishesOffered   = 24
	foodsCompared   = 5
	surelySameFood  = 0.95
	likelySameFood  = 0.45
	sameEnergyShare = 0.25
	basisEstimate   = "оценка бота, микроэлементы неизвестны"
	basisTable      = "таблица USDA"
	sourceBot       = "бот"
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
	f := &forms.Meal{Record: in.Record, Kind: in.Kind, Title: strings.TrimSpace(in.Title), Note: strings.TrimSpace(in.Note), Source: sourceBot}
	if f.Record == "" {
		f.Record = uuid.NewString()
	} else {
		kept, err := a.Tasks.Record(ctx, tasksclient.RecordMeal, f.Record)
		if err != nil {
			return nil, err
		}
		var was tasksclient.Meal
		if err := json.Unmarshal(kept.Data, &was); err != nil {
			return nil, fmt.Errorf("еда %s: %w", f.Record, err)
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
		f.Open()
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
	var unknown []string
	for _, item := range in.Items {
		resolved, hint, err := a.resolveFood(ctx, item)
		if err != nil {
			return nil, err
		}
		if hint != "" {
			unknown = append(unknown, hint)
			continue
		}
		f.Items = append(f.Items, resolved)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("%w: %s. Повтори вызов целиком: выбери food из похожих или передай kcal, protein, fat, carbs на 100 г", models.ErrInvalid, strings.Join(unknown, "; "))
	}
	if f.Title == "" {
		f.Title = itemNames(f.Items)
	}
	if in.Photo != "" {
		f.Photo = a.photoPreview(ctx, in.Photo)
	}
	f.Open()
	return f, a.saveMeal(ctx, f)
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

func (a *App) resolveFood(ctx context.Context, in models.MealItem) (forms.Item, string, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || in.Grams <= 0 {
		return forms.Item{}, "", fmt.Errorf("%w: у каждого продукта нужны name и grams", models.ErrInvalid)
	}
	query := strings.TrimSpace(in.Food)
	if query == "" {
		query = in.Name
	}
	found, err := a.Tasks.Foods(ctx, query, foodsCompared)
	if err != nil {
		return forms.Item{}, "", err
	}
	estimated := in.Per100["kcal"] > 0
	if food, ok := sameFood(found, in.Per100); ok {
		return weighed(in.Name, in.Grams, food.Per100, food.ID, basisTable+": "+food.Name), "", nil
	}
	if estimated {
		return weighed(in.Name, in.Grams, in.Per100, "", basisEstimate), "", nil
	}
	names := make([]string, 0, len(found))
	for _, food := range found {
		names = append(names, fmt.Sprintf("%s (%.0f ккал)", food.Name, food.Per100["kcal"]))
	}
	if len(names) == 0 {
		return forms.Item{}, fmt.Sprintf("«%s» в таблице продуктов нет", query), nil
	}
	return forms.Item{}, fmt.Sprintf("«%s» точно не найдено, похожее: %s", query, strings.Join(names, ", ")), nil
}

func sameFood(found []tasksclient.Food, estimate map[string]float64) (tasksclient.Food, bool) {
	kcal, estimated := estimate["kcal"], estimate["kcal"] > 0
	for _, food := range found {
		switch {
		case food.Match >= surelySameFood:
			return food, true
		case food.Match < likelySameFood:
			return tasksclient.Food{}, false
		case !estimated:
			return food, true
		case math.Abs(food.Per100["kcal"]-kcal) <= kcal*sameEnergyShare:
			return food, true
		}
	}
	return tasksclient.Food{}, false
}

func weighed(name string, grams float64, per100 map[string]float64, id, basis string) forms.Item {
	out := forms.Item{Name: name, Grams: grams, FoodID: id, Basis: basis, Nutrients: map[string]float64{}}
	for key, v := range per100 {
		out.Nutrients[key] = math.Round(v*grams/100*1000) / 1000
	}
	return out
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
