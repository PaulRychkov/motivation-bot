package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	openEstimateWindow = 24 * time.Hour
	historyDays        = 45
	foodSearchTimeout  = 3 * time.Second
	dayLayout          = "2006-01-02"
	verdictRevised     = "revised"
)

type foodCatalogue struct{ tasks *tasksclient.Client }

func (c foodCatalogue) Search(ctx context.Context, query string, limit int) ([]portion.Food, error) {
	found, err := c.tasks.Foods(ctx, query, limit)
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

type pastMeal struct {
	date string
	est  *portion.Estimate
}

func (a *App) pastMeals(ctx context.Context, chatID int64, skip string, before time.Time) []pastMeal {
	var rows []models.MealEstimate
	err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND record <> ? AND recorded_at >= ? AND recorded_at <= ?", chatID, skip, before.UTC().AddDate(0, 0, -historyDays), before.UTC()).
		Order("recorded_at DESC").Find(&rows).Error
	if err != nil {
		a.Log.Warn("прошлые порции", zap.Error(err))
		return nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		a.Log.Warn("таблицы порций", zap.Error(err))
		return nil
	}
	out := make([]pastMeal, 0, len(rows))
	for _, row := range rows {
		var est portion.Estimate
		if err := json.Unmarshal(row.State, &est); err != nil {
			continue
		}
		for i, it := range est.Items {
			est.Items[i].Dish = portion.DishKey(tables, it.Name)
		}
		out = append(out, pastMeal{date: row.Date, est: &est})
	}
	return out
}

func historyOf(past []pastMeal) portion.History {
	list := make([]*portion.Estimate, len(past))
	for i, meal := range past {
		list[i] = meal.est
	}
	return portion.NewEstimateHistory(list)
}

func knownDish(past []pastMeal, dish string) *models.KnownDish {
	if dish == "" {
		return nil
	}
	for _, meal := range past {
		for _, it := range meal.est.Items {
			judged := meal.est.Judged(it.Name)
			if it.Dish != dish || it.Grams.Mid <= 0 || !it.Appraised() && !judged {
				continue
			}
			known := &models.KnownDish{
				Date: meal.date, Said: it.Words(), Grams: math.Round(it.Grams.Mid), Kcal: math.Round(it.Kcal()),
				Weighed: it.Appraised() && it.Evidence.Stated(), Judged: judged, Flags: it.Flags,
			}
			if it.Told != nil {
				known.Brand = it.Told.Brand
			}
			if it.Appraised() {
				known.Appraisal, known.Label, known.Generic = recordedAs(it), models.ProductLabel(it.Told.Label), it.Told.Generic
			}
			return known
		}
	}
	return nil
}

func recordedAs(it portion.Item) *models.Appraisal {
	return &models.Appraisal{
		Grams: it.Grams.Mid, Low: it.Grams.Low, High: it.Grams.High,
		Kcal: it.Per100[portion.Kcal], Protein: it.Per100[portion.Protein], Fat: it.Per100[portion.Fat], Carbs: it.Per100[portion.Carbs], Fiber: it.Per100[portion.Fiber], Alcohol: it.Per100[portion.Alcohol],
		Why: it.Told.Appraisal.Why, Source: it.Told.Appraisal.Source, Weighed: it.Evidence.Stated(), Named: it.Told.Appraisal.Named,
		WeightFrom: it.Told.Appraisal.WeightFrom, WholeOne: it.Told.Appraisal.WholeOne, FoodFrom: it.Told.Appraisal.FoodFrom,
	}
}

func asRecorded(it portion.Item) *models.MealItem {
	out := &models.MealItem{Name: it.Name, Group: string(it.Group), State: string(it.State), Flags: it.Flags, Generic: it.Generic}
	if told := it.Told; told != nil {
		out.English, out.Brand, out.Amount, out.Addition, out.Cafe = told.English, told.Brand, told.Amount, told.Addition, told.Cafe
		out.Label, out.Food, out.Generic = models.ProductLabel(told.Label), told.Query, told.Generic
	}
	if it.Appraised() {
		out.Appraisal = recordedAs(it)
		return out
	}
	out.Appraisal = &models.Appraisal{
		Grams: it.Grams.Mid, Low: it.Grams.Low, High: it.Grams.High,
		Kcal: it.Per100[portion.Kcal], Protein: it.Per100[portion.Protein], Fat: it.Per100[portion.Fat], Carbs: it.Per100[portion.Carbs], Fiber: it.Per100[portion.Fiber], Alcohol: it.Per100[portion.Alcohol],
		Why: it.Basis, Weighed: it.Evidence.Stated(),
	}
	return out
}

func (a *App) estimator(ctx context.Context, chatID int64, skip string, before time.Time) (*portion.Estimator, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, fmt.Errorf("таблицы порций: %w", err)
	}
	return &portion.Estimator{
		Tables: tables, Foods: foodCatalogue{a.Tasks}, History: historyOf(a.pastMeals(ctx, chatID, skip, before)), SearchTimeout: foodSearchTimeout,
	}, nil
}

func (a *App) loadEstimate(ctx context.Context, db *gorm.DB, chatID int64, record string) (*portion.Estimate, bool, error) {
	var row models.MealEstimate
	err := db.WithContext(ctx).Where("chat_id = ? AND record = ?", chatID, record).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("оценка еды: %w", err)
	}
	var est portion.Estimate
	if err := json.Unmarshal(row.State, &est); err != nil {
		return nil, false, fmt.Errorf("оценка еды %s: %w", record, err)
	}
	return &est, true, nil
}

func (a *App) storeEstimate(ctx context.Context, db *gorm.DB, chatID int64, f *forms.Meal, est *portion.Estimate) error {
	state, err := json.Marshal(est)
	if err != nil {
		return fmt.Errorf("оценка еды: %w", err)
	}
	recorded, err := time.Parse(time.RFC3339, f.At)
	if err != nil {
		recorded = time.Now().UTC()
	}
	now := time.Now().UTC()
	row := models.MealEstimate{
		ChatID: chatID, Record: f.Record, Date: f.Date, Title: f.Title, State: datatypes.JSON(state),
		FirstKcal: est.First, CurrentKcal: est.Kcal(), LowerKcal: est.Lower, UpperKcal: est.Upper, Closed: est.Closed,
		Revised: est.Revised(), RecordedAt: recorded, CreatedAt: now, UpdatedAt: now,
	}
	err = db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "chat_id"}, {Name: "record"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"date", "title", "state", "first_kcal", "current_kcal", "lower_kcal", "upper_kcal", "closed", "revised", "recorded_at", "updated_at",
		}),
	}).Create(&row).Error
	if err != nil {
		return fmt.Errorf("оценка еды: %w", err)
	}
	return nil
}

func (a *App) dropEstimate(ctx context.Context, db *gorm.DB, chatID int64, record string) error {
	if err := db.WithContext(ctx).Where("chat_id = ? AND record = ?", chatID, record).Delete(&models.MealEstimate{}).Error; err != nil {
		return fmt.Errorf("оценка еды: %w", err)
	}
	return nil
}

func mealItems(items []portion.Item) []forms.Item {
	out := make([]forms.Item, 0, len(items))
	for _, it := range items {
		out = append(out, forms.Item{
			Name: it.Name, Grams: math.Round(it.Grams.Mid), FoodID: it.FoodID, Basis: basisOf(it),
			Estimated: !it.Evidence.Stated(), Approx: it.Approx, Nutrients: forms.WholeNutrients(it.Nutrients()),
		})
	}
	return out
}

func basisOf(it portion.Item) string {
	parts := slices.DeleteFunc([]string{it.Basis, it.Origin}, func(part string) bool { return part == "" })
	return strings.Join(parts, "; ")
}

func estimateOfMeal(tables *portion.Tables, f *forms.Meal) *portion.Estimate {
	items := make([]portion.Item, 0, len(f.Items))
	for _, it := range f.Items {
		items = append(items, portion.ItemFromTotals(tables, it.Name, it.Grams, portion.Nutrients(it.Nutrients)))
	}
	return portion.NewEstimate(items)
}

func syncEstimate(est *portion.Estimate, f *forms.Meal, now time.Time) {
	var kept []portion.Item
	used := make([]bool, len(est.Items))
	for _, fi := range f.Items {
		for j, ei := range est.Items {
			if used[j] || ei.Name != fi.Name {
				continue
			}
			used[j] = true
			kept = append(kept, ei)
			if math.Abs(ei.Grams.Mid-fi.Grams) > 0.5 {
				probe := &portion.Estimate{Items: []portion.Item{kept[len(kept)-1]}, First: est.First, Lower: est.Lower, Upper: est.Upper, Closed: est.Closed}
				probe.EditGrams(0, fi.Grams, now)
				kept[len(kept)-1] = probe.Items[0]
				est.History = append(est.History, probe.History...)
				est.Lower, est.Upper, est.Closed = 0, 0, false
			}
			break
		}
	}
	est.Items = kept
}

func (a *App) saveMealForm(ctx context.Context, db *gorm.DB, p models.ChatProfile, f *forms.Meal) error {
	if err := a.saveMeal(ctx, f); err != nil {
		return err
	}
	if f.Gone() {
		return a.dropEstimate(ctx, db, p.ChatID, f.Record)
	}
	est, known, err := a.loadEstimate(ctx, db, p.ChatID, f.Record)
	if err != nil || !known {
		return err
	}
	syncEstimate(est, f, time.Now().UTC())
	return a.storeEstimate(ctx, db, p.ChatID, f, est)
}

func changesRow(it models.MealReviseItem) bool { return it.Remove || it.Appraisal != nil }

func revisionFrom(in models.MealRevise) portion.Revision {
	out := portion.Revision{Verdict: portion.Verdict(in.Verdict), TotalKcal: in.TotalKcal}
	for _, it := range in.Items {
		if changesRow(it) {
			continue
		}
		out.Items = append(out.Items, portion.ItemRevision{Name: it.Name, Verdict: portion.Verdict(it.Verdict), Grams: it.Grams})
	}
	return out
}

func rowChangesOf(in models.MealRevise) []models.MealReviseItem {
	var out []models.MealReviseItem
	for _, it := range in.Items {
		if changesRow(it) {
			out = append(out, it)
		}
	}
	return out
}

func macrosOf(t portion.Totals) models.Macros {
	return models.Macros{Kcal: t.Kcal, Protein: t.Protein, Fat: t.Fat, Carbs: t.Carbs}
}

func mealLines(items []portion.Item) []models.MealLine {
	out := make([]models.MealLine, 0, len(items))
	for _, it := range items {
		n := it.Nutrients()
		line := models.MealLine{
			Name: it.Name, Grams: math.Round(it.Grams.Mid), Kcal: math.Round(n[portion.Kcal]), Protein: math.Round(n[portion.Protein]),
			Fat: math.Round(n[portion.Fat]), Carbs: math.Round(n[portion.Carbs]), Basis: basisOf(it), Flags: it.Flags,
			Brand: it.Marked(), Said: it.Words(),
			Low: math.Round(it.Grams.Low), High: math.Round(it.Grams.High), Weighed: it.Evidence.Stated(), Appraised: it.Appraised(), Per100: macrosPer100(it.Per100),
		}
		if it.Told != nil {
			line.Label, line.Cafe = models.ProductLabel(it.Told.Label), it.Told.Cafe
		}
		line.Item = asRecorded(it)
		out = append(out, line)
	}
	return out
}

func macrosPer100(n portion.Nutrients) map[string]float64 {
	out := map[string]float64{}
	for _, key := range []string{portion.Kcal, portion.Protein, portion.Fat, portion.Carbs, portion.Fiber} {
		if v, ok := n[key]; ok {
			out[key] = v
		}
	}
	return out
}

func possible(tables *portion.Tables, items []portion.Item) error {
	if wrong := portion.Impossible(tables, items); len(wrong) > 0 {
		return fmt.Errorf("%w: так не бывает, не записано: %s", models.ErrInvalid, strings.Join(wrong, "; "))
	}
	return nil
}

func reworded(was portion.Item, in models.MealReviseItem) portion.Line {
	line := was.AsTold()
	if in.Amount != "" {
		line.Amount, line.Grams, line.Count = in.Amount, 0, 0
		line.Guess, line.GuessLow, line.GuessHigh = 0, 0, 0
	}
	if in.Brand != "" {
		line.Brand = in.Brand
	}
	if in.Generic != "" {
		line.Generic = in.Generic
		line.Group, line.State, line.English, line.Query, line.Label, line.Per100 = "", "", "", "", portion.Label{}, nil
	}
	if in.Label != (models.ProductLabel{}) {
		line.Label, line.Per100 = portion.Label(in.Label), nil
	}
	if len(in.Per100) > 0 {
		line.Per100 = portion.Nutrients(in.Per100)
	}
	line.Appraisal = (*portion.Appraisal)(in.Appraisal)
	return line
}

func (a *App) changeRows(ctx context.Context, chatID int64, est *portion.Estimate, record string, changes []models.MealReviseItem, now time.Time) error {
	if len(changes) == 0 {
		return nil
	}
	reader, err := a.estimator(ctx, chatID, record, now)
	if err != nil {
		return err
	}
	for _, change := range changes {
		i, err := est.Find(change.Name)
		if err != nil {
			return fmt.Errorf("%w: %v", models.ErrInvalid, err)
		}
		if change.Remove {
			est.Forget(i)
			continue
		}
		est.Replace(i, reader.Estimate(ctx, []portion.Line{reworded(est.Items[i], change)}).Items[0], now)
	}
	return nil
}

func (a *App) reviseMealForm(ctx context.Context, db *gorm.DB, p models.ChatProfile, f *forms.Meal, rev portion.Revision, changes []models.MealReviseItem) (portion.Change, *portion.Estimate, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return portion.Change{}, nil, fmt.Errorf("таблицы порций: %w", err)
	}
	if err := a.takeKept(ctx, f); err != nil {
		return portion.Change{}, nil, err
	}
	est, known, err := a.loadEstimate(ctx, db, p.ChatID, f.Record)
	if err != nil {
		return portion.Change{}, nil, err
	}
	now := time.Now().UTC()
	if known {
		syncEstimate(est, f, now)
	} else {
		est = estimateOfMeal(tables, f)
	}
	before := est.Totals()
	if err := a.changeRows(ctx, p.ChatID, est, f.Record, changes, now); err != nil {
		return portion.Change{}, nil, err
	}
	change := portion.Change{Before: before, After: est.Totals()}
	if len(est.Items) == 0 {
		f.Drop()
		return change, est, a.saveMealForm(ctx, db, p, f)
	}
	if len(changes) == 0 || rev.Verdict != "" || rev.TotalKcal > 0 || len(rev.Items) > 0 {
		if change, err = est.Revise(rev, now); err != nil {
			return portion.Change{}, nil, fmt.Errorf("%w: %v", models.ErrInvalid, err)
		}
		change.Before = before
	}
	if err := possible(tables, est.Items); err != nil {
		return portion.Change{}, nil, err
	}
	f.Items, f.Remarks, f.Confirmed = mealItems(est.Items), portion.Remarks(est.Items), rev.Verdict == portion.VerdictRight
	if err := a.saveMeal(ctx, f); err != nil {
		return portion.Change{}, nil, err
	}
	return change, est, a.storeEstimate(ctx, db, p.ChatID, f, est)
}

func (a *App) reviseFromButton(ctx context.Context, db *gorm.DB, p models.ChatProfile, f *forms.Meal) error {
	_, _, err := a.reviseMealForm(ctx, db, p, f, portion.Revision{Verdict: portion.Verdict(f.Verdict)}, nil)
	return err
}

func (a *App) mealFormRow(ctx context.Context, db *gorm.DB, chatID int64, ref string) (models.Form, error) {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#№"))
	q := db.WithContext(ctx).Where("chat_id = ? AND kind = ? AND status <> ?", chatID, forms.KindMeal, models.FormCancelled)
	if ref != "" {
		if len(ref) < 4 {
			return models.Form{}, fmt.Errorf("%w: номер записи слишком короткий: %q", models.ErrInvalid, ref)
		}
		q = q.Where("subject LIKE ?", mealSubject(ref)+"%")
	}
	var rows []models.Form
	if err := q.Order("updated_at DESC").Limit(1).Find(&rows).Error; err != nil {
		return models.Form{}, fmt.Errorf("запись о еде: %w", err)
	}
	if len(rows) == 0 {
		if ref == "" {
			return models.Form{}, fmt.Errorf("%w: записанной еды ещё нет", models.ErrInvalid)
		}
		return models.Form{}, fmt.Errorf("%w: еды #%s нет", models.ErrInvalid, ref)
	}
	return rows[0], nil
}

func (a *App) ReviseMeal(ctx context.Context, chatID int64, in models.MealRevise) (models.MealRevision, error) {
	ctx, cancel := detached(ctx)
	defer cancel()
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.MealRevision{}, err
	}
	found, err := a.mealFormRow(ctx, a.DB, chatID, in.Meal)
	if err != nil {
		return models.MealRevision{}, err
	}
	var row models.Form
	var meal *forms.Meal
	var out models.MealRevision
	err = a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockingRows(tx).Where("id = ? AND chat_id = ?", found.ID, chatID).First(&row).Error; err != nil {
			return fmt.Errorf("форма: %w", err)
		}
		form, err := forms.Load(row.Kind, row.State)
		if err != nil {
			return err
		}
		var ok bool
		if meal, ok = form.(*forms.Meal); !ok {
			return fmt.Errorf("%w: это не запись о еде", models.ErrInvalid)
		}
		meal.Show()
		change, est, err := a.reviseMealForm(ctx, tx, p, meal, revisionFrom(in), rowChangesOf(in))
		if err != nil {
			return err
		}
		state, err := json.Marshal(meal)
		if err != nil {
			return fmt.Errorf("состояние формы: %w", err)
		}
		row.State, row.Status, row.Title, row.UpdatedAt = datatypes.JSON(state), statusOf(meal), meal.View().Title, time.Now().UTC()
		if err := tx.Model(&models.Form{}).Where("id = ?", row.ID).
			Updates(map[string]any{"state": row.State, "status": row.Status, "title": row.Title, "updated_at": row.UpdatedAt}).Error; err != nil {
			return err
		}
		out = revisionCard(meal, est, change)
		return nil
	})
	if err != nil {
		return models.MealRevision{}, err
	}
	view := meal.View()
	a.showForm(ctx, p, row, view)
	out.Card, out.Beside = view.Plain(), a.mealsBesideShown(ctx, meal.Date, meal.Record)
	meal.Verdict = in.Verdict
	if meal.Verdict == "" {
		meal.Verdict = verdictRevised
	}
	a.noteFormSave(ctx, p, meal, nil)
	return out, nil
}

func revisionCard(meal *forms.Meal, est *portion.Estimate, change portion.Change) models.MealRevision {
	out := models.MealRevision{
		Record: meal.Record, Number: models.MealNumber(meal.Record), Title: meal.Title, Date: meal.Date, Deleted: meal.Gone(),
		Before: macrosOf(change.Before), After: macrosOf(change.After), Answer: change.After.Answer(),
	}
	for _, it := range est.Items {
		out.Rows = append(out.Rows, models.MealRow{Name: it.Name, Grams: math.Round(it.Grams.Mid), Estimated: !it.Evidence.Stated(), Kcal: math.Round(it.Kcal())})
	}
	return out
}

func (a *App) OpenEstimate(ctx context.Context, chatID int64, record string) (models.OpenEstimate, bool, error) {
	query := a.DB.WithContext(ctx).Where("chat_id = ?", chatID)
	if record == "" {
		query = query.Where("updated_at >= ?", time.Now().UTC().Add(-openEstimateWindow))
	} else {
		query = query.Where("record = ?", record)
	}
	var rows []models.MealEstimate
	if err := query.Order("updated_at DESC").Limit(1).Find(&rows).Error; err != nil {
		return models.OpenEstimate{}, false, fmt.Errorf("оценка еды: %w", err)
	}
	if len(rows) == 0 {
		return models.OpenEstimate{}, false, nil
	}
	row := rows[0]
	var est portion.Estimate
	if err := json.Unmarshal(row.State, &est); err != nil {
		return models.OpenEstimate{}, false, fmt.Errorf("оценка еды %s: %w", row.Record, err)
	}
	lines, past := mealLines(est.Items), a.pastMeals(ctx, chatID, row.Record, row.RecordedAt)
	for i, it := range est.Items {
		lines[i].Known = knownDish(past, it.Dish)
	}
	totals := est.Totals()
	out := models.OpenEstimate{
		Record: row.Record, Number: models.MealNumber(row.Record), Date: row.Date, RecordedAt: row.RecordedAt, MadeAt: row.CreatedAt, RevisedAt: row.UpdatedAt,
		Title: row.Title, Kcal: totals.Kcal, Protein: totals.Protein, Fat: totals.Fat, Carbs: totals.Carbs,
		FirstKcal: row.FirstKcal, Closed: row.Closed, Verdicts: []models.EstimateVerdict{}, Lines: lines,
		Beside: a.mealsBesideShown(ctx, row.Date, row.Record),
	}
	if out.Title == "" {
		out.Title = est.Names()
	}
	for _, s := range est.History {
		out.Verdicts = append(out.Verdicts, models.EstimateVerdict{Verdict: string(s.Verdict), Item: s.Item, Grams: s.Grams, Before: s.Before, After: s.After, At: s.At})
	}
	return out, true, nil
}

func newRecordID(chatID int64, token string) string {
	if token == "" {
		return uuid.NewString()
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%d:%s", chatID, token))).String()
}

func (a *App) openedMeal(ctx context.Context, chatID int64, token string) (models.FormCard, bool, error) {
	if token == "" {
		return models.FormCard{}, false, nil
	}
	told, err := a.mealForms(ctx, chatID)
	if err != nil {
		return models.FormCard{}, false, err
	}
	for _, meal := range told {
		if meal.Token != token {
			continue
		}
		card, err := a.FormByID(ctx, chatID, meal.id)
		if err != nil {
			return models.FormCard{}, false, err
		}
		card.Answer, card.Record = meal.Answer(), meal.Record
		return card, true, nil
	}
	return models.FormCard{}, false, nil
}
