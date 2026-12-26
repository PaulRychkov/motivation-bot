package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	brandAbsent     = "в интернете не нашлось"
	brandUnfinished = "поиск в интернете не закончился, в следующий раз поищется снова"
	notAppraised    = "вес и состав взяты по таблице обычных порций: оценка не получилась"
	sameRecipe      = "состав как в записи %s"
	appraisalFailed = "ещё не записано: оценка порций не получена. Вызови log_meal ещё раз с теми же строками"
)

var (
	listRounds      = []string{"list check 1", "list check 2"}
	appraisalRounds = []string{"appraisal 1", "appraisal 2"}
)

func labelFact(label models.ProductLabel, per100 map[string]float64) string {
	if label.Source == "" {
		return ""
	}
	fact := fmt.Sprintf("страница продукта «%s»: на 100 г %.0f ккал, Б %.1f, Ж %.1f, У %.1f", label.Title, per100[portion.Kcal], per100[portion.Protein], per100[portion.Fat], per100[portion.Carbs])
	if label.Pack > 0 {
		fact += fmt.Sprintf(", порция или упаковка %.0f г", label.Pack)
	}
	if label.Piece > 0 {
		fact += fmt.Sprintf(", штука %.0f г", label.Piece)
	}
	if label.Pieces > 1 {
		fact += fmt.Sprintf(", %.0f шт в упаковке", label.Pieces)
	}
	return fact + ", " + label.Source
}

func knownFact(known *models.KnownDish) string {
	if known == nil {
		return ""
	}
	fact := fmt.Sprintf("прежняя оценка той же еды, %s: %.0f г, %.0f ккал", dayWords(known.Date), known.Grams, known.Kcal)
	if known.Said != "" {
		fact += ", его слова тогда: «" + known.Said + "»"
	}
	switch {
	case known.Weighed:
		fact += ", вес он назвал сам"
	case known.Judged:
		fact += ", эти числа он уже поправил или подтвердил"
	}
	return fact
}

func facts(lines ...string) []string {
	return slices.DeleteFunc(lines, func(line string) bool { return line == "" })
}

func (s FormScope) context() string {
	if strings.TrimSpace(s.Earlier) != "" {
		return s.Earlier
	}
	return s.Said
}

func (s FormScope) sheetOf(tables *portion.Tables, items []models.MealItem, lines []models.MealLine) appraise.Sheet {
	sheet := appraise.Sheet{Earlier: s.context(), Said: s.Asked}
	for i, it := range items {
		told := portion.Line{Name: it.Name, English: it.English, Brand: it.Brand, Amount: it.Amount, Group: it.Group, State: it.State, Flags: it.Flags}
		row := appraise.Row{Name: it.Name, Said: it.Amount, Brand: it.Brand, Flags: it.Flags, Told: appraise.ToldIn(tables, told)}
		if it.Grams > 0 {
			row.Told.Grams = it.Grams
		}
		if it.Guess > 0 && it.GuessLow > 0 && it.GuessHigh > 0 {
			row.Low, row.High = it.GuessLow, it.GuessHigh
		}
		var known *models.KnownDish
		if i < len(lines) {
			known = lines[i].Known
		}
		row.Facts = facts(labelFact(it.Label, it.Per100), knownFact(known))
		row.Web = it.Label.Source == "" && known == nil && (it.Brand != "" || it.Cafe)
		sheet.Rows = append(sheet.Rows, row)
	}
	return sheet
}

func plainName(tables *portion.Tables, name, brandName string, label models.ProductLabel, plain string) string {
	if label.Source == "" && plain != "" && (brandName != "" || len(tables.Unknown(name)) > 0) {
		return plain
	}
	return ""
}

func (s FormScope) draftOf(ctx context.Context, in *models.MealReport) (models.MealDraft, error) {
	draft, err := s.Core.DraftMeal(ctx, s.ChatID, models.FormOpening{Kind: forms.KindMeal, RunID: s.RunID, Meal: in})
	var refused *coreclient.StatusError
	if errors.As(err, &refused) && refused.Status == http.StatusBadRequest {
		return draft, err
	}
	if err != nil {
		s.logger().Warn("остальная еда дня и прежние порции недоступны", zap.Error(err))
	}
	if len(draft.Lines) != len(in.Items) {
		draft.Lines = linesOf(in.Items)
	}
	return draft, nil
}

func (s FormScope) weighed(ctx context.Context, in *models.MealReport) ([]string, []unfound, error) {
	draft, err := s.draftOf(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	checked := make(chan models.FoodCheck, 1)
	go func() { checked <- s.checkList(ctx, draft) }()
	failure := s.appraise(ctx, in.Items, draft.Lines)
	list := <-checked
	if len(list.Wrong) > 0 && slices.ContainsFunc(listRounds, s.Desk.first) {
		return nil, nil, fmt.Errorf("ещё не записано, список еды расходится со словами Павла: %s. Исправь список и вызови log_meal ещё раз со всеми строками этой записи; еду, которая уже есть в другой записи дня, не повторяй%s", strings.Join(list.Wrong, "; "), s.howRead(ctx))
	}
	if err := s.appraisedAgain(failure); err != nil {
		return nil, nil, err
	}
	missed, late := s.addMissed(ctx, in, list.Missed)
	if err := s.appraisedAgain(late); err != nil {
		return nil, nil, err
	}
	if failure != nil || late != nil {
		return append(list.Wrong, notAppraised), missed, nil
	}
	return list.Wrong, missed, nil
}

func (s FormScope) appraisedAgain(failure error) error {
	if failure == nil {
		return nil
	}
	s.logger().Warn("порции не оценены", zap.Error(failure))
	if slices.ContainsFunc(appraisalRounds, s.Desk.first) {
		return errors.New(appraisalFailed)
	}
	return nil
}

func (s FormScope) addMissed(ctx context.Context, in *models.MealReport, foods []models.MissedFood) ([]unfound, error) {
	if len(foods) == 0 {
		return nil, nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, err
	}
	args := make([]mealItemArgs, len(foods))
	for i, food := range foods {
		args[i] = asRead(food.FoodWords)
		if s.unsaid(tables, food.Amount) != "" {
			args[i].Amount = ""
		}
	}
	listed := make([]string, len(in.Items))
	for i, it := range in.Items {
		listed[i] = it.Name
	}
	items, missed, err := s.eaten(ctx, args, listed...)
	if err != nil {
		s.logger().Warn("слова о пропущенной еде не разобраны", zap.Error(err))
		items = make([]models.MealItem, len(foods))
		for i, food := range foods {
			items[i] = models.MealItem{Name: food.Food}
		}
	}
	added := *in
	added.Items = items
	draft, err := s.draftOf(ctx, &added)
	if err != nil {
		draft.Lines = linesOf(items)
	}
	failure := s.appraise(ctx, items, draft.Lines)
	for i := len(items) - 1; i >= 0; i-- {
		if at := foods[i].Instead; at >= 1 && at <= len(listed) {
			in.Items[at-1] = items[i]
		}
	}
	for i := len(items) - 1; i >= 0; i-- {
		if foods[i].Instead == 0 {
			in.Items = slices.Insert(in.Items, min(foods[i].After, len(in.Items)), items[i])
		}
	}
	return missed, failure
}

func (s FormScope) howRead(ctx context.Context) string {
	if s.ReadFood == nil {
		return ""
	}
	foods := s.ReadFood(ctx)
	if len(foods) == 0 {
		return ""
	}
	return ".\nТак его слова прочитаны отдельно, без твоего списка. Возьми отсюда то, чего в списке нет или что записано под чужим именем; верные строки не меняй и не сливай:\n" + models.FoodWordsText(foods)
}

func linesOf(items []models.MealItem) []models.MealLine {
	out := make([]models.MealLine, len(items))
	for i, it := range items {
		out[i] = models.MealLine{Name: it.Name, Brand: it.Brand, Said: it.Amount, Flags: it.Flags, Label: it.Label, Cafe: it.Cafe}
	}
	return out
}

func (s FormScope) checkList(ctx context.Context, draft models.MealDraft) models.FoodCheck {
	if s.CheckMeal == nil || len(draft.Lines) == 0 {
		return models.FoodCheck{}
	}
	list, err := s.CheckMeal(ctx, draft)
	if err != nil {
		s.logger().Warn("список еды не сверен со словами", zap.Error(err))
	}
	return list
}

func (s FormScope) appraise(ctx context.Context, items []models.MealItem, lines []models.MealLine) error {
	if s.Appraise == nil || len(items) == 0 {
		return nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return err
	}
	sheet := s.sheetOf(tables, items, lines)
	var asked []int
	var rows []appraise.Row
	for i, row := range sheet.Rows {
		if i < len(lines) && recalled(row, &items[i], lines[i].Known) {
			continue
		}
		asked, rows = append(asked, i), append(rows, row)
	}
	if len(asked) == 0 {
		return nil
	}
	sheet.Rows = rows
	portions, err := s.Appraise(ctx, sheet)
	if err != nil {
		return err
	}
	for k, i := range asked {
		items[i].Appraisal = &portions[k].Appraisal
		items[i].Generic = plainName(tables, items[i].Name, items[i].Brand, items[i].Label, portions[k].Plain)
	}
	return nil
}

func recalled(row appraise.Row, it *models.MealItem, known *models.KnownDish) bool {
	if known == nil || known.Appraisal == nil || !sameNotes(it.Flags, known.Flags) || it.Label.Source != "" && !samePage(it.Label, known.Label) {
		return false
	}
	portion, ok := row.Recalled(*known.Appraisal, sameText(it.Amount, known.Said))
	if !ok {
		return false
	}
	if math.Round(portion.Grams) != math.Round(known.Appraisal.Grams) {
		portion.Why = fmt.Sprintf(sameRecipe, dayWords(known.Date))
	}
	it.Appraisal, it.Generic = &portion, known.Generic
	return true
}

func sameNotes(a, b []string) bool {
	return !slices.ContainsFunc(a, func(note string) bool { return !slices.Contains(b, note) }) &&
		!slices.ContainsFunc(b, func(note string) bool { return !slices.Contains(a, note) })
}

func samePage(a, b models.ProductLabel) bool {
	a.Sized = b.Sized
	return a == b
}

func sameText(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func unfoundWords(missed []unfound, sourced func(name string) (page, plain string)) []string {
	var out []string
	for _, m := range missed {
		page, plain := sourced(m.name)
		if page != "" {
			continue
		}
		why := brandAbsent
		if m.err != nil && !errors.Is(m.err, brand.ErrNotBrand) {
			why = brandUnfinished
		}
		gap := fmt.Sprintf("%s (%s): %s", m.name, m.said, why)
		if plain != "" {
			gap += "; оценено как обычный продукт: " + plain
		}
		out = append(out, gap)
	}
	return out
}

func sourcedItems(items []models.MealItem) func(string) (string, string) {
	return func(name string) (string, string) {
		for _, it := range items {
			if it.Name == name && it.Appraisal != nil {
				return it.Appraisal.Source, it.Generic
			}
		}
		return "", ""
	}
}

func sourcedRows(rows []models.MealReviseItem) func(string) (string, string) {
	return func(name string) (string, string) {
		for _, row := range rows {
			if row.Name == name && row.Appraisal != nil {
				return row.Appraisal.Source, row.Generic
			}
		}
		return "", ""
	}
}
