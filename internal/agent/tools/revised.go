package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type reviseItemArgs struct {
	Name      string  `json:"name"`
	Verdict   string  `json:"verdict"`
	Grams     float64 `json:"grams"`
	Amount    string  `json:"amount"`
	Brand     string  `json:"brand"`
	BrandSaid string  `json:"brand_said"`
	Remove    bool    `json:"remove"`
}

type reviseArgs struct {
	Meal      string           `json:"meal"`
	Verdict   string           `json:"verdict"`
	TotalKcal float64          `json:"total_kcal"`
	Items     []reviseItemArgs `json:"items"`
}

const (
	verdictWrong    = "wrong"
	makeLess        = "make_less"
	makeMore        = "make_more"
	verdictReread   = "reread"
	rereadsMost     = 2
	sameKcalShare   = 0.3
	sameKcalLeast   = 40.0
	movedAtLeast    = 0.5
	recordRefLength = 8

	unseenRecord   = "Павел написал свои слова раньше, чем увидел эту запись, оценить её числа он ещё не мог. Еда уже оценена по его словам, ответь ему. Менять можно только то, что записано не так, как он сказал: amount, brand, grams или remove"
	movedAlready   = "%s: по этим словам Павла уже %s на %.0f ккал, обратной стороны он не называл. Ничего не меняй, ответь ему"
	judgedAlready  = "%s: по этим словам Павла уже пересчитано, дальше — только после его нового ответа. Остальное, что он назвал, исправь и ответь ему"
	wholeRecord    = "вся запись"
	recordDropped  = "Запись #%s удалена целиком, в ней больше нет строк. Было: %s."
	nothingAsked   = "нечего пересчитывать: нужен verdict, total_kcal или items"
	numberNotSaid  = "в словах Павла нет числа %s: grams и total_kcal — только числа, которые он назвал. Без числа передай verdict, вес посчитает оценка"
	unknownVerdict = "verdict бывает make_less, make_more, wrong или right, а не «%s»"
	reviseFailed   = "не пересчитано: оценка порций не получена (%w). Вызови revise_meal ещё раз так же"
	movedEarlier   = "По этим же его словам запись уже исправлена, новая оценка её подтвердила. Ответь по строкам ниже: что было, когда он это написал, что стало и почему."
	nothingMoved   = "Оценка заново дала близкие числа, запись не изменилась. Скажи это одной фразой и разбери по строкам: что взято из его слов, что со страницы марки, а что оценено и в каких пределах (пределы есть в rows): ошибка возможна там."
)

func plainVerdict(said string) string {
	switch said {
	case makeLess:
		return forms.VerdictLower
	case makeMore:
		return forms.VerdictHigher
	}
	return said
}

func (in reviseArgs) plain() reviseArgs {
	in.Verdict = plainVerdict(in.Verdict)
	in.Items = slices.Clone(in.Items)
	for i, it := range in.Items {
		in.Items[i].Verdict = plainVerdict(it.Verdict)
	}
	return in
}

func reviews(verdict string) bool {
	return verdict == verdictWrong || verdict == forms.VerdictLower || verdict == forms.VerdictHigher
}

func (it reviseItemArgs) reviewed() bool {
	return !it.Remove && it.Grams <= 0 && (reviews(it.Verdict) || strings.TrimSpace(it.Amount) != "" || strings.TrimSpace(it.Brand) != "" || it.Verdict == "")
}

func (it reviseItemArgs) corrects() bool {
	return it.Remove || it.Grams > 0 || strings.TrimSpace(it.Amount) != "" || strings.TrimSpace(it.Brand) != ""
}

func (in reviseArgs) sound() error {
	if in.Verdict == "" && in.TotalKcal <= 0 && len(in.Items) == 0 {
		return errors.New(nothingAsked)
	}
	verdicts := []string{in.Verdict}
	for _, it := range in.Items {
		verdicts = append(verdicts, it.Verdict)
	}
	for _, v := range verdicts {
		if v != "" && v != forms.VerdictRight && !reviews(v) {
			return fmt.Errorf(unknownVerdict, v)
		}
	}
	return nil
}

func (s FormScope) numbersSaid(tables *portion.Tables, in reviseArgs) error {
	if strings.TrimSpace(s.Said) == "" {
		return nil
	}
	said := tables.Numbers(s.Said)
	figures := []float64{in.TotalKcal}
	for _, it := range in.Items {
		figures = append(figures, it.Grams)
	}
	for _, v := range figures {
		if v > 0 && !slices.Contains(said, v) {
			return fmt.Errorf(numberNotSaid, strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	return nil
}

func (s FormScope) openedRecord(ctx context.Context, ref string) (models.OpenEstimate, error) {
	record, err := s.record(ctx, tasksclient.RecordMeal, ref)
	if err != nil {
		return models.OpenEstimate{}, err
	}
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID, record)
	if err != nil {
		return models.OpenEstimate{}, fmt.Errorf("запись о еде не прочиталась: %w", err)
	}
	if found {
		return open, nil
	}
	if record == "" {
		return models.OpenEstimate{}, errors.New("за последние сутки записанной еды нет, назови номер записи в meal")
	}
	kept, err := tasksclient.New(s.Tasks).Record(ctx, tasksclient.RecordMeal, record)
	if err != nil {
		return models.OpenEstimate{}, err
	}
	meal, err := models.DayMealOf(kept)
	if err != nil {
		return models.OpenEstimate{}, err
	}
	return models.OpenEstimate{Record: meal.Record, Number: meal.Number, Date: kept.Date, Title: meal.Title, Lines: meal.Lines}, nil
}

func (s FormScope) reviewedTimes(open models.OpenEstimate, name string) int {
	times := 0
	for _, v := range open.Verdicts {
		if v.Verdict == verdictReread && v.Item == name && !s.Told.IsZero() && v.At.After(s.Told) {
			times++
		}
	}
	return times
}

func (s FormScope) mayJudge(open models.OpenEstimate, in reviseArgs) error {
	judges := reviews(in.Verdict) || slices.ContainsFunc(in.Items, func(it reviseItemArgs) bool { return it.reviewed() && !it.corrects() })
	if !judges || s.Told.IsZero() {
		return nil
	}
	if open.MadeAt.After(s.Told) {
		return errors.New(unseenRecord)
	}
	if reviews(in.Verdict) && !slices.ContainsFunc(open.Lines, func(l models.MealLine) bool { return s.reviewedTimes(open, l.Name) < rereadsMost }) {
		return fmt.Errorf(judgedAlready, wholeRecord)
	}
	return nil
}

func (s FormScope) movedBy(open models.OpenEstimate, name string) float64 {
	moved := 0.0
	for _, v := range open.Verdicts {
		if v.Verdict == verdictReread && (name == "" || v.Item == name) && !s.Told.IsZero() && v.At.After(s.Told) {
			moved += v.After - v.Before
		}
	}
	return moved
}

func wayOf(ways models.MealWays, name string) string {
	for _, food := range ways.Foods {
		if _, same := portion.Named([]string{name}, food.Food); same && name != "" {
			return food.Way
		}
	}
	return ways.All
}

func (s FormScope) turnsBack(ctx context.Context, open models.OpenEstimate, name, verdict string) error {
	moved := s.movedBy(open, name)
	back, way := verdict == forms.VerdictHigher && moved < 0, models.WayMore
	if verdict == forms.VerdictLower {
		back, way = moved > 0, models.WayLess
	}
	if !back || s.ReadWays == nil || wayOf(s.ReadWays(ctx), name) == way {
		return nil
	}
	done := "уменьшено"
	if moved > 0 {
		done = "увеличено"
	}
	return fmt.Errorf(movedAlready, cmp.Or(name, wholeRecord), done, math.Abs(moved))
}

func (s FormScope) keepsHisWay(ctx context.Context, in reviseArgs, open models.OpenEstimate) error {
	if err := s.turnsBack(ctx, open, "", in.Verdict); err != nil {
		return err
	}
	names := lineNames(open.Lines)
	for _, it := range in.Items {
		at, ok := portion.Named(names, it.Name)
		if !ok || it.corrects() {
			continue
		}
		if err := s.turnsBack(ctx, open, names[at], it.Verdict); err != nil {
			return err
		}
	}
	return nil
}

func lineNames(lines []models.MealLine) []string {
	names := make([]string, len(lines))
	for i, l := range lines {
		names[i] = l.Name
	}
	return names
}

func (s FormScope) amountOf(tables *portion.Tables, name, amount string, recorded []string) string {
	amount = strings.TrimSpace(amount)
	if amount == "" || strings.TrimSpace(s.Said) == "" {
		return amount
	}
	if s.unsaid(tables, amount) != "" {
		return ""
	}
	amount = tables.OwnAmount(amount, name)
	others := slices.DeleteFunc(slices.Clone(recorded), func(other string) bool { return other == name })
	kept := ""
	for _, message := range []string{s.Asked, s.Said} {
		if strings.TrimSpace(message) == "" {
			continue
		}
		if spoken := tables.Spoken(amount, name, "", others, message); len(spoken) > len(kept) {
			kept = spoken
		}
	}
	return kept
}

func (s FormScope) revisedRows(tables *portion.Tables, in reviseArgs, open models.OpenEstimate) ([]models.MealReviseItem, error) {
	names := lineNames(open.Lines)
	rows := make([]models.MealReviseItem, 0, len(in.Items))
	for _, it := range in.Items {
		at, ok := portion.Named(names, it.Name)
		if !ok {
			return nil, fmt.Errorf("в записи #%s нет «%s», там: %s. Новую еду записывает log_meal", open.Number, it.Name, strings.Join(names, "; "))
		}
		row := models.MealReviseItem{Name: names[at], Remove: it.Remove}
		if !it.Remove {
			if err := s.gramsOfAnother(row.Name, it.Grams, names); err != nil {
				return nil, err
			}
			row.Grams, row.Amount = it.Grams, s.amountOf(tables, row.Name, it.Amount, names)
		}
		if it.Verdict == forms.VerdictRight {
			row.Verdict = it.Verdict
		}
		if it.reviewed() && !it.corrects() && s.reviewedTimes(open, row.Name) >= rereadsMost {
			return nil, fmt.Errorf(judgedAlready, row.Name)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

type review struct {
	sheet appraise.Sheet
	asked []bool
	line  []int
}

func directionOf(verdict string) appraise.Direction {
	switch verdict {
	case forms.VerdictLower:
		return appraise.Lower
	case forms.VerdictHigher:
		return appraise.Higher
	}
	return ""
}

func toldAs(tables *portion.Tables, line models.MealLine, amount string) appraise.Told {
	return appraise.ToldIn(tables, portion.Line{Name: line.Name, Brand: line.Brand, Flags: line.Flags, Amount: amount})
}

func rowOf(rows []models.MealReviseItem, name string) int {
	return slices.IndexFunc(rows, func(r models.MealReviseItem) bool { return r.Name == name })
}

func (in reviseArgs) disputes(rows []models.MealReviseItem, name string) bool {
	whole, at := reviews(in.Verdict), rowOf(rows, name)
	if at < 0 {
		return whole
	}
	if rows[at].Grams > 0 {
		return rows[at].Label.Source != ""
	}
	return whole && in.Items[at].Verdict != forms.VerdictRight || in.Items[at].reviewed()
}

func onlyPortion(line models.MealLine, row models.MealReviseItem, told appraise.Told) bool {
	return row.Amount != "" && row.Brand == "" && line.Appraised && line.Per100[portion.Kcal] > 0 && told.Kcal == 0 && told.Kcal100 == 0 && told.Nutrient.Grams == 0
}

func recipeOf(per100 map[string]float64) *models.Appraisal {
	return &models.Appraisal{
		Kcal: per100[portion.Kcal], Protein: per100[portion.Protein], Fat: per100[portion.Fat], Carbs: per100[portion.Carbs], Fiber: per100[portion.Fiber],
	}
}

func (s FormScope) reviewOf(tables *portion.Tables, in reviseArgs, open models.OpenEstimate, rows []models.MealReviseItem, pages map[string]productPage) review {
	out := review{sheet: appraise.Sheet{Earlier: s.context(), Said: s.Asked, Want: directionOf(in.Verdict)}}
	for i, line := range open.Lines {
		at := rowOf(rows, line.Name)
		if at >= 0 && rows[at].Remove {
			continue
		}
		row := appraise.Row{
			Name: line.Name, Said: line.Said, Brand: line.Brand, Flags: line.Flags, Was: &appraise.Before{Grams: line.Grams, Kcal: line.Kcal, Why: line.Basis},
			Told: toldAs(tables, line, line.Said),
		}
		label, per100 := line.Label, line.Per100
		if line.Weighed && row.Told == (appraise.Told{}) {
			row.Told.Grams = line.Grams
		}
		page, renewed := pages[line.Name]
		if renewed {
			label, per100 = page.label, page.per100
		}
		asked := in.disputes(rows, line.Name)
		if at >= 0 {
			row.Want = directionOf(in.Items[at].Verdict)
			if rows[at].Amount != "" {
				row.Said, row.Told = rows[at].Amount, toldAs(tables, line, rows[at].Amount)
			}
			if rows[at].Grams > 0 {
				row.Told = appraise.Told{Grams: rows[at].Grams}
			}
			if rows[at].Label.Source != "" {
				label, per100 = rows[at].Label, rows[at].Per100
			}
			if rows[at].Brand != "" {
				row.Brand = rows[at].Brand
			}
			if !renewed && onlyPortion(line, rows[at], row.Told) {
				row.Recipe = recipeOf(line.Per100)
			}
		}
		if asked && !line.Appraised && row.Want == "" && out.sheet.Want == "" {
			row.Was = &appraise.Before{}
		}
		row.Facts = facts(labelFact(label, per100), knownFact(line.Known))
		row.Web = asked && label.Source == "" && (row.Brand != "" || line.Cafe)
		out.sheet.Rows, out.asked, out.line = append(out.sheet.Rows, row), append(out.asked, asked), append(out.line, i)
	}
	return out
}

func (s FormScope) reappraised(ctx context.Context, tables *portion.Tables, in reviseArgs, open models.OpenEstimate, rows []models.MealReviseItem) ([]models.MealReviseItem, map[string]string, error) {
	why := map[string]string{}
	if s.Appraise == nil {
		return rows, why, nil
	}
	pages := s.searchDisputed(ctx, tables, in, open.Lines, rows)
	r := s.reviewOf(tables, in, open, rows, pages)
	if !slices.Contains(r.asked, true) {
		return rows, why, nil
	}
	portions, err := s.Appraise(ctx, r.sheet)
	if err != nil {
		return nil, nil, fmt.Errorf(reviseFailed, err)
	}
	for k, p := range portions {
		line := open.Lines[r.line[k]]
		if !r.asked[k] {
			continue
		}
		why[line.Name] = p.Why
		at := rowOf(rows, line.Name)
		page, renewed := pages[line.Name]
		if at < 0 && !renewed && line.Appraised && r.sheet.Want == "" && sameEnough(p.Grams*p.Kcal/100, line.Kcal) {
			why[line.Name] = cmp.Or(line.Basis, p.Why)
			continue
		}
		if at < 0 {
			rows, at = append(rows, models.MealReviseItem{Name: line.Name}), len(rows)
		}
		rows[at].Appraisal, rows[at].Grams = &p.Appraisal, 0
		label := line.Label
		if renewed {
			label, rows[at].Label, rows[at].Per100 = page.label, page.label, page.per100
		}
		if rows[at].Label.Source != "" {
			label = rows[at].Label
		}
		rows[at].Generic = plainName(tables, line.Name, r.sheet.Rows[k].Brand, label, p.Plain)
	}
	return rows, why, nil
}

func sameEnough(now, before float64) bool {
	return math.Abs(now-before) <= max(sameKcalLeast, sameKcalShare*before)
}

func (s FormScope) revise(ctx context.Context, in reviseArgs) (models.MealRevision, []string, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	if err := errors.Join(in.sound(), s.numbersSaid(tables, in)); err != nil {
		return models.MealRevision{}, nil, err
	}
	open, err := s.openedRecord(ctx, in.Meal)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	if err := s.mayJudge(open, in); err != nil {
		return models.MealRevision{}, nil, err
	}
	if err := s.keepsHisWay(ctx, in, open); err != nil {
		return models.MealRevision{}, nil, err
	}
	rows, err := s.revisedRows(tables, in, open)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	missed, err := s.searchMarked(ctx, in, rows, open.Lines)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	rows, why, err := s.reappraised(ctx, tables, in, open, rows)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	req := models.MealRevise{Meal: open.Record[:min(len(open.Record), recordRefLength)], TotalKcal: in.TotalKcal, Items: rows}
	if in.Verdict == forms.VerdictRight {
		req.Verdict = in.Verdict
	}
	if req.Verdict == "" && req.TotalKcal <= 0 && len(req.Items) == 0 {
		return s.unmoved(open, why), nil, nil
	}
	done, err := s.Core.ReviseMeal(ctx, s.ChatID, req)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	if done.Deleted {
		done.Answer = fmt.Sprintf(recordDropped, done.Number, strings.Join(lineNames(open.Lines), "; "))
	} else {
		before, movedSince := s.whenHeWrote(open)
		if movedSince {
			done.Before = energyOf(before)
		}
		if report := changes(before, done.Rows, why); report != "" {
			done.Answer += "\n" + report
		}
	}
	return done, unfoundWords(missed, sourcedRows(rows)), nil
}

func (s FormScope) whenHeWrote(open models.OpenEstimate) (lines []models.MealLine, movedSince bool) {
	lines = slices.Clone(open.Lines)
	if s.Told.IsZero() || open.MadeAt.After(s.Told) {
		return lines, false
	}
	seen := make([]bool, len(lines))
	for _, v := range open.Verdicts {
		at := slices.IndexFunc(lines, func(l models.MealLine) bool { return l.Name == v.Item })
		if at < 0 || !v.At.After(s.Told) {
			continue
		}
		lines[at].Kcal -= v.After - v.Before
		if !seen[at] {
			seen[at], lines[at].Grams = true, v.Grams
		}
	}
	for i, line := range open.Lines {
		movedSince = movedSince || differs(lines[i], line.Grams, line.Kcal)
	}
	return lines, movedSince
}

func energyOf(lines []models.MealLine) models.Macros {
	var total models.Macros
	for _, line := range lines {
		total.Kcal += line.Kcal
	}
	return total
}

func differs(was models.MealLine, grams, kcal float64) bool {
	return was.Grams > 0 && math.Abs(grams-was.Grams) >= movedAtLeast || math.Abs(kcal-was.Kcal) >= movedAtLeast
}

func stood(line models.MealLine) string {
	if line.Grams <= 0 {
		return fmt.Sprintf("%.0f ккал", line.Kcal)
	}
	return fmt.Sprintf("%s г, %.0f ккал", figure(math.Round(line.Grams)), line.Kcal)
}

func (s FormScope) unmoved(open models.OpenEstimate, why map[string]string) models.MealRevision {
	total := models.Macros{Kcal: open.Kcal, Protein: open.Protein, Fat: open.Fat, Carbs: open.Carbs}
	out := models.MealRevision{Record: open.Record, Number: open.Number, Title: open.Title, Date: open.Date, Before: total, After: total, Beside: open.Beside, Answer: nothingMoved}
	for _, line := range open.Lines {
		out.Rows = append(out.Rows, models.MealRow{Name: line.Name, Grams: line.Grams, Estimated: !line.Weighed, Kcal: line.Kcal})
	}
	before, movedSince := s.whenHeWrote(open)
	if movedSince {
		out.Answer, out.Before = movedEarlier, energyOf(before)
	}
	if report := changes(before, out.Rows, why); report != "" {
		out.Answer += "\n" + report
	}
	return out
}

func changes(before []models.MealLine, rows []models.MealRow, why map[string]string) string {
	var out []string
	taken := make([]bool, len(before))
	for _, row := range rows {
		at := -1
		for i, was := range before {
			if !taken[i] && was.Name == row.Name {
				at = i
				break
			}
		}
		if at < 0 {
			continue
		}
		taken[at] = true
		was, reason := before[at], why[row.Name]
		if reason != "" {
			reason = " Почему: " + reason
		}
		switch {
		case differs(was, row.Grams, row.Kcal):
			out = append(out, fmt.Sprintf("- %s: было %s → стало %s г, %.0f ккал.%s", row.Name, stood(was), figure(row.Grams), row.Kcal, reason))
		case reason != "":
			out = append(out, fmt.Sprintf("- %s: без изменений, %s г, %.0f ккал.%s", row.Name, figure(row.Grams), row.Kcal, reason))
		}
	}
	for i, was := range before {
		if !taken[i] {
			out = append(out, fmt.Sprintf("- %s: убрано, было %s.", was.Name, stood(was)))
		}
	}
	return strings.Join(out, "\n")
}
