package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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

type mealMoment struct {
	date  string
	at    time.Time
	clock string
	whole bool
}

const (
	clockLayout   = "15:04"
	dayMarkLayout = "02.01"
	noonHour      = 12
)

func (a *App) mealMoment(ctx context.Context, p models.ChatProfile, in models.MealReport, kept tasksclient.Record) (mealMoment, error) {
	loc, now := a.location(p), time.Now().UTC()
	today := a.dayAt(ctx, p.ChatID, loc, now, now).Date
	out := mealMoment{at: now, date: today, whole: in.WholeDay}
	switch {
	case in.At != nil:
		out.at = in.At.UTC()
		out.date = a.dayAt(ctx, p.ChatID, loc, out.at, now).Date
	case in.Date != "" && in.Date != today && in.Date != logic.LocalDate(now, loc):
		day, err := time.ParseInLocation(dayLayout, in.Date, loc)
		if err != nil {
			return out, fmt.Errorf("%w: день %q", models.ErrInvalid, in.Date)
		}
		out.at, out.date, out.whole = day.Add(noonHour*time.Hour).UTC(), in.Date, true
	case in.Date == "" && kept.At != nil:
		out.at, out.date = kept.At.UTC(), firstOf(kept.Date, a.dayAt(ctx, p.ChatID, loc, kept.At.UTC(), now).Date)
	}
	if out.at.After(now.Add(time.Hour)) {
		return out, fmt.Errorf("%w: еда в будущем", models.ErrInvalid)
	}
	var marks []string
	if day, err := time.Parse(dayLayout, out.date); err == nil && out.date != today {
		marks = append(marks, day.Format(dayMarkLayout))
	}
	if !out.whole {
		marks = append(marks, out.at.In(loc).Format(clockLayout))
	}
	out.clock = strings.Join(marks, " ")
	return out, nil
}

var (
	titleDate     = regexp.MustCompile(`(^|\p{L}*[^\d\p{L}.,])(\d{1,2})\.(0[1-9]|1[0-2])(\.(?:20\d{2}|\d{2}))?($|[^\d])`)
	titleMonth    = regexp.MustCompile(`(?i)(^|[^\p{L}])(за\s+)\d{1,2}\s+(?:января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря)(?:\s+20\d{2}(?:\s+года)?)?($|[^\p{L}])`)
	titleDayWord  = regexp.MustCompile(`(?i)(^|\p{L}*[^\p{L}])(сегодня|позавчера|вчера)($|[^\p{L}])`)
	otherDayAfter = []string{"с", "со", "от", "из", "как"}
)

const dayOfFoodAfter = "за"

func wordBefore(lead string) string { return strings.ToLower(strings.TrimSpace(lead)) }

func nextDoor(day time.Time, dayOfMonth, month string) bool {
	return slices.ContainsFunc([]int{-1, 1}, func(shift int) bool {
		near := day.AddDate(0, 0, shift).Format(dayMarkLayout)
		return near == dayOfMonth+"."+month || near == "0"+dayOfMonth+"."+month
	})
}

func markedLike(day time.Time, year string) string {
	switch len(year) {
	case len(".2006"):
		return day.Format(dayMarkLayout + ".2006")
	case len(".06"):
		return day.Format(dayMarkLayout + ".06")
	}
	return day.Format(dayMarkLayout)
}

func datedTitle(title, date string) string {
	day, err := time.Parse(dayLayout, date)
	if err != nil {
		return title
	}
	title = titleDate.ReplaceAllStringFunc(title, func(found string) string {
		parts := titleDate.FindStringSubmatch(found)
		lead, dayOfMonth, month, year, tail := parts[1], parts[2], parts[3], parts[4], parts[5]
		before := wordBefore(lead)
		surelyADate := year != "" || before == dayOfFoodAfter || nextDoor(day, dayOfMonth, month)
		if slices.Contains(otherDayAfter, before) || !surelyADate {
			return found
		}
		return lead + markedLike(day, year) + tail
	})
	title = titleMonth.ReplaceAllString(title, "${1}${2}"+day.Format(dayMarkLayout)+"${3}")
	return titleDayWord.ReplaceAllStringFunc(title, func(found string) string {
		parts := titleDayWord.FindStringSubmatch(found)
		if slices.Contains(otherDayAfter, wordBefore(parts[1])) {
			return found
		}
		return parts[1] + day.Format(dayMarkLayout) + parts[3]
	})
}

func (a *App) reportedMeal(ctx context.Context, p models.ChatProfile, in models.MealReport, run *uuid.UUID) (*forms.Meal, error) {
	for _, it := range in.Items {
		if strings.TrimSpace(it.Name) == "" {
			return nil, fmt.Errorf("%w: у каждого продукта нужен name", models.ErrInvalid)
		}
	}
	f := &forms.Meal{Record: in.Record, Token: in.Token, Kind: in.Kind, Title: strings.TrimSpace(in.Title), Note: strings.TrimSpace(in.Note), Source: sourceBot, Run: runName(run)}
	var err error
	if in.Record, err = a.toldRecord(ctx, p, in, f.Run); err != nil {
		return nil, err
	}
	f.Record = in.Record
	var kept tasksclient.Record
	if f.Record == "" {
		f.Record = newRecordID(p.ChatID, in.Token)
	} else {
		var was tasksclient.Meal
		if was, kept, err = a.keptMeal(ctx, f.Record); err != nil {
			return nil, err
		}
		f.Kind, f.Title, f.Photo = firstOf(f.Kind, was.Kind), firstOf(f.Title, typedTitle(was)), was.Photo
		for _, it := range was.Items {
			f.Items = append(f.Items, forms.Item(it))
		}
	}
	moment, err := a.mealMoment(ctx, p, in, kept)
	if err != nil {
		return nil, err
	}
	f.Date, f.At, f.Clock, f.WholeDay = moment.date, moment.at.Format(time.RFC3339), moment.clock, moment.whole
	f.Title = datedTitle(f.Title, moment.date)
	switch {
	case in.WholeDay:
		f.Kind = ""
	case f.Kind == "" && !moment.whole && in.Record == "":
		f.Kind = mealKindAt(moment.at.In(a.location(p)))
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
	est, err := a.estimator(ctx, p.ChatID, f.Record, moment.at)
	if err != nil {
		return nil, err
	}
	res := est.Estimate(ctx, est.Tables.SplitAll(linesOf(in.Items)))
	for _, failure := range res.SearchErrors {
		a.Log.Warn("поиск продукта", zap.Error(failure))
	}
	if err := possible(est.Tables, res.Items); err != nil {
		return nil, err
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
	return f, nil
}

const (
	sameListLeast  = 4
	sameListShare  = 0.7
	sameRunShare   = 0.5
	sameNameShare  = 0.5
	mealFormsShown = 50
	sameMealWindow = 2 * time.Hour
)

type mealTelling struct {
	run    string
	kind   string
	moment mealMoment
	items  []models.MealItem
}

func (t mealTelling) fits(meal *forms.Meal) bool {
	if t.moment.whole != meal.AllDay() {
		return false
	}
	if t.moment.whole {
		return true
	}
	if t.kind != "" && meal.Kind != "" && t.kind != meal.Kind {
		return false
	}
	at, err := time.Parse(time.RFC3339, meal.At)
	return err == nil && t.moment.at.Sub(at).Abs() <= sameMealWindow
}

func typedTitle(was tasksclient.Meal) string {
	items := make([]forms.Item, 0, len(was.Items))
	for _, it := range was.Items {
		items = append(items, forms.Item(it))
	}
	if was.Title == itemNames(items) {
		return ""
	}
	return was.Title
}

func (a *App) toldBefore(ctx context.Context, chatID int64, told mealTelling) (string, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return "", fmt.Errorf("таблицы порций: %w", err)
	}
	recorded, err := a.mealForms(ctx, chatID)
	if err != nil {
		return "", err
	}
	var said []string
	for _, line := range tables.SplitAll(linesOf(told.items)) {
		said = append(said, portion.DishKey(tables, line.Name))
	}
	for _, meal := range recorded {
		if meal.Date != told.moment.date || meal.Record == "" || len(meal.Items) == 0 || !told.fits(meal.Meal) {
			continue
		}
		known := make([]string, len(meal.Items))
		for i, it := range meal.Items {
			known[i] = portion.DishKey(tables, it.Name)
		}
		share := sharedNames(said, known)
		if told.run != "" && meal.Run == told.run && share >= sameRunShare || len(said) >= sameListLeast && share >= sameListShare {
			return meal.Record, nil
		}
	}
	return "", nil
}

type mealForm struct {
	*forms.Meal
	id uuid.UUID
}

func (a *App) mealForms(ctx context.Context, chatID int64) ([]mealForm, error) {
	var rows []models.Form
	if err := a.DB.WithContext(ctx).Where("chat_id = ? AND kind = ? AND status <> ?", chatID, forms.KindMeal, models.FormCancelled).
		Order("updated_at DESC").Limit(mealFormsShown).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("записи о еде: %w", err)
	}
	out := make([]mealForm, 0, len(rows))
	for _, row := range rows {
		form, err := forms.Load(row.Kind, row.State)
		if err != nil {
			a.Log.Warn("форма еды не читается", zap.Error(err))
			continue
		}
		if meal, ok := form.(*forms.Meal); ok {
			out = append(out, mealForm{Meal: meal, id: row.ID})
		}
	}
	return out, nil
}

func sharedNames(a, b []string) float64 {
	used := make([]bool, len(b))
	same := 0
	for _, name := range a {
		for i, other := range b {
			if !used[i] && sameName(name, other) {
				used[i], same = true, same+1
				break
			}
		}
	}
	return float64(same) / float64(max(len(a), len(b)))
}

func sameName(a, b string) bool {
	wa, wb := strings.Fields(a), strings.Fields(b)
	common := 0
	for _, w := range wa {
		if slices.Contains(wb, w) {
			common++
		}
	}
	return common > 0 && float64(common) >= sameNameShare*float64(max(len(wa), len(wb)))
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
			Name: strings.TrimSpace(it.Name), English: it.English, Brand: it.Brand, Amount: it.Amount, Addition: it.Addition, Label: portion.Label(it.Label), Grams: it.Grams, Count: it.Count, Group: it.Group, State: it.State,
			Flags: it.Flags, Per100: portion.Nutrients(it.Per100), Guess: it.Guess, GuessLow: it.GuessLow, GuessHigh: it.GuessHigh, PieceGuess: it.PieceG, PackGuess: it.PackG,
			Query: strings.TrimSpace(it.Food), Generic: it.Generic, Cafe: it.Cafe, Appraisal: (*portion.Appraisal)(it.Appraisal),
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
