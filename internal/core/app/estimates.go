package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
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
	factorWindowDays   = 180
	openEstimateWindow = 24 * time.Hour
	historyDays        = 45
	foodSearchTimeout  = 3 * time.Second
	recordNumberLength = 8
	dayLayout          = "2006-01-02"
	verdictRevised     = "revised"
	correctionTold     = 0.03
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

func (a *App) pastPortions(ctx context.Context, chatID int64, skip string, before time.Time) portion.History {
	var rows []models.MealEstimate
	err := a.DB.WithContext(ctx).
		Where("chat_id = ? AND record <> ? AND recorded_at >= ? AND recorded_at <= ?", chatID, skip, before.UTC().AddDate(0, 0, -historyDays), before.UTC()).
		Order("recorded_at DESC").Find(&rows).Error
	if err != nil {
		a.Log.Warn("прошлые порции", zap.Error(err))
		return nil
	}
	list := make([]*portion.Estimate, 0, len(rows))
	for _, row := range rows {
		var est portion.Estimate
		if err := json.Unmarshal(row.State, &est); err != nil {
			continue
		}
		list = append(list, &est)
	}
	return portion.NewEstimateHistory(list)
}

func (a *App) estimator(ctx context.Context, chatID int64, skip string, before time.Time) (*portion.Estimator, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, fmt.Errorf("таблицы порций: %w", err)
	}
	return &portion.Estimator{
		Tables: tables, Foods: foodCatalogue{a.Tasks}, History: a.pastPortions(ctx, chatID, skip, before),
		Factors: a.factorsBesides(ctx, chatID, skip), SearchTimeout: foodSearchTimeout,
	}, nil
}

func (a *App) foodFactors(ctx context.Context, db *gorm.DB, chatID int64) portion.FactorSet {
	set := portion.FactorSet{Groups: map[portion.Group]portion.Factor{}, Dishes: map[string]portion.Factor{}}
	var rows []models.FoodFactor
	if err := db.WithContext(ctx).Where("chat_id = ?", chatID).Find(&rows).Error; err != nil {
		a.Log.Warn("поправки порций", zap.Error(err))
		return set
	}
	for _, r := range rows {
		f := portion.Factor{Log: r.LogFactor, Weight: r.Weight, At: r.UpdatedAt}
		switch r.Scope {
		case portion.ScopeAll:
			set.All = f
		case portion.ScopeGroup:
			set.Groups[portion.Group(r.Key)] = f
		case portion.ScopeDish:
			set.Dishes[r.Key] = f
		}
	}
	return set
}

func (a *App) factorsBesides(ctx context.Context, chatID int64, record string) portion.FactorSet {
	if record == "" {
		return a.foodFactors(ctx, a.DB, chatID)
	}
	now := time.Now().UTC()
	taught, err := a.contributions(ctx, a.DB, chatID, record, now)
	if err != nil {
		a.Log.Warn("поправки порций", zap.Error(err))
		return portion.FactorSet{}
	}
	return portion.FitFactors(taught, now)
}

func (a *App) contributions(ctx context.Context, db *gorm.DB, chatID int64, besides string, now time.Time) ([]portion.Contribution, error) {
	var rows []models.MealEstimate
	if err := db.WithContext(ctx).Where("chat_id = ? AND record <> ? AND revised = ? AND updated_at >= ?", chatID, besides, true, now.AddDate(0, 0, -factorWindowDays)).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("оценки еды: %w", err)
	}
	var out []portion.Contribution
	for _, row := range rows {
		var est portion.Estimate
		if err := json.Unmarshal(row.State, &est); err != nil {
			a.Log.Warn("оценка еды не читается", zap.String("record", row.Record), zap.Error(err))
			continue
		}
		out = append(out, est.Contributions(row.UpdatedAt)...)
	}
	return out, nil
}

func (a *App) RefitFactors(ctx context.Context) {
	var chats []int64
	if err := a.DB.WithContext(ctx).Model(&models.MealEstimate{}).Distinct().Pluck("chat_id", &chats).Error; err != nil {
		a.Log.Warn("поправки порций", zap.Error(err))
		return
	}
	for _, chatID := range chats {
		if err := a.refitFactors(ctx, a.DB, chatID); err != nil {
			a.Log.Warn("поправки порций", zap.Error(err))
		}
	}
}

func (a *App) refitFactors(ctx context.Context, db *gorm.DB, chatID int64) error {
	now := time.Now().UTC()
	taught, err := a.contributions(ctx, db, chatID, "", now)
	if err != nil {
		return err
	}
	set := portion.FitFactors(taught, now)
	var out []models.FoodFactor
	add := func(scope, key string, f portion.Factor) {
		if f.Weight > 0 {
			out = append(out, models.FoodFactor{ChatID: chatID, Scope: scope, Key: key, LogFactor: f.Log, Weight: f.Weight, UpdatedAt: now})
		}
	}
	add(portion.ScopeAll, portion.ScopeAll, set.All)
	for g, f := range set.Groups {
		add(portion.ScopeGroup, string(g), f)
	}
	for d, f := range set.Dishes {
		add(portion.ScopeDish, d, f)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("chat_id = ?", chatID).Delete(&models.FoodFactor{}).Error; err != nil {
			return fmt.Errorf("поправки порций: %w", err)
		}
		if len(out) == 0 {
			return nil
		}
		return tx.Create(&out).Error
	})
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
	return a.refitFactors(ctx, db, chatID)
}

func mealItems(items []portion.Item) []forms.Item {
	out := make([]forms.Item, 0, len(items))
	for _, it := range items {
		out = append(out, forms.Item{
			Name: it.Name, Grams: math.Round(it.Grams.Mid), FoodID: it.FoodID, Basis: basisOf(it),
			Estimated: !it.Evidence.Stated(), Approx: it.Approx, Nutrients: map[string]float64(it.Nutrients()),
		})
	}
	return out
}

func basisOf(it portion.Item) string {
	parts := []string{it.Basis}
	if times := it.Corrected(); math.Abs(times-1) >= correctionTold {
		parts = append(parts, fmt.Sprintf("с поправкой ×%s по твоим словам о порциях", strings.Replace(strconv.FormatFloat(times, 'f', 2, 64), ".", ",", 1)))
	}
	if it.Origin != "" {
		parts = append(parts, it.Origin)
	}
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
	if err := a.storeEstimate(ctx, db, p.ChatID, f, est); err != nil {
		return err
	}
	return a.refitFactors(ctx, db, p.ChatID)
}

func revisionFrom(in models.MealRevise) portion.Revision {
	out := portion.Revision{Verdict: portion.Verdict(in.Verdict), TotalKcal: in.TotalKcal}
	for _, it := range in.Items {
		if it.Reread() {
			continue
		}
		out.Items = append(out.Items, portion.ItemRevision{Name: it.Name, Verdict: portion.Verdict(it.Verdict), Grams: it.Grams})
	}
	return out
}

func rereadOf(in models.MealRevise) []models.MealReviseItem {
	var out []models.MealReviseItem
	for _, it := range in.Items {
		if it.Reread() {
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
		out = append(out, models.MealLine{
			Name: it.Name, Grams: math.Round(it.Grams.Mid), Kcal: math.Round(n[portion.Kcal]), Protein: math.Round(n[portion.Protein]),
			Fat: math.Round(n[portion.Fat]), Carbs: math.Round(n[portion.Carbs]), Basis: basisOf(it), Flags: it.Flags,
			Brand: it.Marked(), Said: it.Words(),
		})
	}
	return out
}

func possible(tables *portion.Tables, items []portion.Item) error {
	if wrong := portion.Impossible(tables, items); len(wrong) > 0 {
		return fmt.Errorf("%w: так не бывает, не записано: %s", models.ErrInvalid, strings.Join(wrong, "; "))
	}
	return nil
}

func (a *App) DraftMeal(ctx context.Context, chatID int64, in models.MealReport) ([]models.MealLine, error) {
	est, err := a.estimator(ctx, chatID, in.Record, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	res := est.Estimate(ctx, est.Tables.SplitAll(linesOf(in.Items)))
	return mealLines(res.Items), possible(est.Tables, res.Items)
}

func (a *App) rereadItems(ctx context.Context, chatID int64, est *portion.Estimate, record string, items []models.MealReviseItem, now time.Time) error {
	for _, it := range items {
		i, err := est.Find(it.Name)
		if err != nil {
			return fmt.Errorf("%w: %v", models.ErrInvalid, err)
		}
		if it.Remove {
			est.Forget(i)
			continue
		}
		reader, err := a.estimator(ctx, chatID, record, now)
		if err != nil {
			return err
		}
		est.Reread(i, portion.Reading{
			Amount: it.Amount, Generic: it.Generic, Brand: it.Brand, Label: portion.Label(it.Label), Per100: portion.Nutrients(it.Per100),
			PieceGuess: it.PieceG, PackGuess: it.PackG,
		}, func(line portion.Line) portion.Item { return reader.Estimate(ctx, []portion.Line{line}).Items[0] }, now)
	}
	return nil
}

func (a *App) reviseMealForm(ctx context.Context, db *gorm.DB, p models.ChatProfile, f *forms.Meal, rev portion.Revision, reread []models.MealReviseItem) (portion.Change, *portion.Estimate, error) {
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
	if err := a.rereadItems(ctx, p.ChatID, est, f.Record, reread, now); err != nil {
		return portion.Change{}, nil, err
	}
	change := portion.Change{Before: before, After: est.Totals()}
	if len(reread) == 0 || rev.Verdict != "" || rev.TotalKcal > 0 || len(rev.Items) > 0 {
		if change, err = est.Revise(rev, now); err != nil {
			return portion.Change{}, nil, fmt.Errorf("%w: %v", models.ErrInvalid, err)
		}
		change.Before = before
	}
	if err := possible(tables, est.Items); err != nil {
		return portion.Change{}, nil, err
	}
	f.Items, f.Confirmed = mealItems(est.Items), rev.Verdict == portion.VerdictRight
	if err := a.saveMeal(ctx, f); err != nil {
		return portion.Change{}, nil, err
	}
	if err := a.storeEstimate(ctx, db, p.ChatID, f, est); err != nil {
		return portion.Change{}, nil, err
	}
	return change, est, a.refitFactors(ctx, db, p.ChatID)
}

func (a *App) reviseFromButton(ctx context.Context, db *gorm.DB, p models.ChatProfile, f *forms.Meal) error {
	_, _, err := a.reviseMealForm(ctx, db, p, f, portion.Revision{Verdict: portion.Verdict(f.Verdict)}, nil)
	return err
}

func mealNumber(record string) string { return record[:min(len(record), recordNumberLength)] }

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
		change, est, err := a.reviseMealForm(ctx, tx, p, meal, revisionFrom(in), rereadOf(in))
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
	out.Card = view.Plain()
	meal.Verdict = in.Verdict
	if meal.Verdict == "" {
		meal.Verdict = verdictRevised
	}
	a.noteFormSave(ctx, p, meal, nil)
	return out, nil
}

func revisionCard(meal *forms.Meal, est *portion.Estimate, change portion.Change) models.MealRevision {
	out := models.MealRevision{
		Record: meal.Record, Number: mealNumber(meal.Record), Title: meal.Title,
		Before: macrosOf(change.Before), After: macrosOf(change.After), Answer: change.After.Answer(),
	}
	for _, it := range est.Items {
		out.Rows = append(out.Rows, models.MealRow{Name: it.Name, Grams: math.Round(it.Grams.Mid), Estimated: !it.Evidence.Stated(), Kcal: math.Round(it.Kcal())})
	}
	return out
}

func (a *App) OpenEstimate(ctx context.Context, chatID int64) (models.OpenEstimate, bool, error) {
	var rows []models.MealEstimate
	err := a.DB.WithContext(ctx).Where("chat_id = ? AND updated_at >= ?", chatID, time.Now().UTC().Add(-openEstimateWindow)).
		Order("updated_at DESC").Limit(1).Find(&rows).Error
	if err != nil {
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
	totals := est.Totals()
	out := models.OpenEstimate{
		Record: row.Record, Number: mealNumber(row.Record), Date: row.Date, RecordedAt: row.RecordedAt, RevisedAt: row.UpdatedAt,
		Title: row.Title, Kcal: totals.Kcal, Protein: totals.Protein, Fat: totals.Fat, Carbs: totals.Carbs,
		FirstKcal: row.FirstKcal, Closed: row.Closed, Verdicts: []models.EstimateVerdict{}, Lines: mealLines(est.Items),
	}
	if out.Title == "" {
		out.Title = est.Names()
	}
	for _, s := range est.History {
		out.Verdicts = append(out.Verdicts, models.EstimateVerdict{Verdict: string(s.Verdict), Item: s.Item, Before: s.Before, After: s.After, At: s.At})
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
		card.Answer = meal.Answer()
		return card, true, nil
	}
	return models.FormCard{}, false, nil
}
