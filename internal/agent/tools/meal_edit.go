package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	less = "less"
	more = "more"

	unseenPage = "%s: страница %s не открывается, числа с неё не проверены. Возьми их со страницы, которая открылась, или не передавай per_100 и from — состав оценится сам"
	otherRow   = "строка %d в этой записи — «%s», а «%s» — строка %d. Повтори вызов с верной строкой"
	noSuchRow  = "«%s» в этой записи нет, в ней:\n%s\nНужна другая запись — назови её номер в meal"

	recipeLeast = 0.6
	recipeMost  = 1.6
)

type rowChange struct {
	foodArgs
	Row       int    `json:"row"`
	Of        string `json:"of"`
	Remove    bool   `json:"remove"`
	Recheck   bool   `json:"recheck"`
	Direction string `json:"direction"`
	Part      string `json:"part"`
}

type mealEdit struct {
	Meal      string      `json:"meal"`
	Title     string      `json:"title"`
	Date      string      `json:"date"`
	Time      string      `json:"time"`
	TotalKcal float64     `json:"total_kcal"`
	Recheck   bool        `json:"recheck"`
	Direction string      `json:"direction"`
	Changes   []rowChange `json:"changes"`
	Add       []foodArgs  `json:"add"`
	Confirm   string      `json:"confirm"`
	Undo      bool        `json:"undo"`
}

func (in mealEdit) empty() bool {
	return in.Title == "" && in.Date == "" && in.Time == "" && in.TotalKcal == 0 && !in.Recheck && in.Direction == "" && len(in.Changes) == 0 && len(in.Add) == 0
}

func (in mealEdit) foods() []foodArgs {
	out := slices.Clone(in.Add)
	for _, c := range in.Changes {
		out = append(out, c.foodArgs)
	}
	return out
}

func directionOf(said string) (appraise.Direction, error) {
	switch strings.TrimSpace(said) {
	case "":
		return "", nil
	case less:
		return appraise.Lower, nil
	case more:
		return appraise.Higher, nil
	}
	return "", fmt.Errorf("direction бывает less или more, а не %q", said)
}

func (s Scope) addEditMeal(to *Static) {
	way := enumProp([]string{less, more}, "по смыслу его слов: less — еды или калорий должно стать меньше («завышено», «было чуть-чуть», не доел), more — больше. Уточнил только состав, напиток или марку — не передавай")
	recheck := prop("boolean", "оценить заново: Павел считает число неверным или уточнил размер словами, а точного веса нет")
	to.Add("edit_meal",
		"Изменить записанную еду: поправить строку, убрать, добавить, перенести на другой день, удалить целиком (remove у всех строк). Меняются только названные строки, остальные остаются как были. Про часть внутри одной строки («курицы было мало») — part этой строки, строку не дели. «Удали» после разговора о еде — убрать эту еду (remove у её строки). Удаление всей записи или нескольких строк — в два вызова: первый только покажет, что исчезнет, и даст confirm. Вернёт, что было и что стало.",
		obj(map[string]any{
			"meal": prop("string", "номер записи; пусто — последняя записанная"),
			"changes": listOf(foodSchema(map[string]any{
				"row": prop("integer", "номер строки в записи"), "of": prop("string", "как эта строка записана сейчас"), "remove": prop("boolean", "убрать строку"), "recheck": recheck, "direction": way,
				"part": prop("string", "часть составного блюда, о количестве которой он говорит: «курица», «соус». Меняется только она, его слова о ней — в amount"),
			}, "row", "of"), "строки, о которых речь: передавай только то, что меняется"),
			"add":        listOf(foodSchema(nil, "name"), "забытая еда этой же записи"),
			"direction":  way,
			"recheck":    recheck,
			"total_kcal": prop("number", "итог всей записи в ккал, если Павел сам его назвал"),
			"title":      prop("string", "новое название"),
			"date":       prop("string", "перенести на день: YYYY-MM-DD, «сегодня», «вчера»"),
			"time":       prop("string", "время еды, HH:MM"),
			"undo":       prop("boolean", "true — вернуть запись точно такой, какой она была до твоих изменений в этом ответе; записанное в нём же — убрать"),
			"confirm":    prop("string", "код из ответа первого вызова на удаление; передавай, только если исчезнуть должно именно это"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in mealEdit
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Undo {
				return s.undoMeal(ctx, in.Meal, s.token("edit_meal", args))
			}
			if in.empty() {
				return "", errors.New("нечего менять: нужны changes, add, direction, recheck, total_kcal, title, date или time")
			}
			return s.editMeal(ctx, in, s.token("edit_meal", args))
		})
}

func recordedItem(l models.MealLine) models.MealItem {
	if l.Item != nil {
		return *l.Item
	}
	out := models.MealItem{Name: l.Name, Brand: l.Brand, Amount: l.Said}
	if l.Grams > 0 {
		k := 100 / l.Grams
		out.Appraisal = &models.Appraisal{Grams: l.Grams, Low: l.Low, High: l.High, Kcal: l.Kcal * k, Protein: l.Protein * k, Fat: l.Fat * k, Carbs: l.Carbs * k, Why: l.Basis, Weighed: l.Weighed}
	}
	return out
}

func (s Scope) editMeal(ctx context.Context, in mealEdit, token string) (string, error) {
	open, err := s.opened(ctx, in.Meal)
	if err != nil {
		return "", err
	}
	rows, err := s.changedRows(open.Lines, in)
	if err != nil {
		return "", err
	}
	if err := s.confirmRemoval(open, in); err != nil {
		return "", err
	}
	if err := s.sourced(ctx, in.foods()); err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return s.deleteMeal(ctx, open)
	}
	s.Undo.changing(open)
	want, err := directionOf(in.Direction)
	if err != nil {
		return "", err
	}
	if err := s.acquaint(ctx, open.Record, rows[len(rows)-len(in.Add):]); err != nil {
		return "", err
	}
	notes, err := s.measure(ctx, rows, want)
	if err != nil {
		return "", err
	}
	if err := honoured(rows, open.Lines, in, want); err != nil {
		return "", err
	}
	if in.TotalKcal > 0 {
		if err := reach(rows, in.TotalKcal); err != nil {
			return "", err
		}
	}
	report := models.MealReport{Record: open.Record, Title: in.Title, Token: token}
	if strings.TrimSpace(in.Date) != "" || strings.TrimSpace(in.Time) != "" {
		day := in.Date
		if strings.TrimSpace(day) == "" {
			day = open.Date
		}
		if report.At, err = s.moment(day, in.Time); err != nil {
			return "", err
		}
		if report.Date, err = s.day(day); err != nil {
			return "", err
		}
	}
	for _, r := range rows {
		report.Items = append(report.Items, r.item)
	}
	if _, err := s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &report}); err != nil {
		return "", err
	}
	return s.mealSaved(ctx, open.Record, "Исправлено", open.Lines, notes)
}

func (s Scope) deleteMeal(ctx context.Context, open models.OpenEstimate) (string, error) {
	in := models.MealRevise{Meal: open.Record}
	for _, l := range open.Lines {
		in.Items = append(in.Items, models.MealReviseItem{Name: l.Name, Remove: true})
	}
	done, err := s.Core.ReviseMeal(ctx, s.ChatID, in)
	if err != nil {
		return "", err
	}
	if !done.Deleted {
		return "", errors.New("запись не удалилась, проверь её через meals_of_day")
	}
	out := fmt.Sprintf("Удалена целиком запись #%s за %s «%s», %.0f ккал.\n", open.Number, dayWords(open.Date), open.Title, totalOf(open.Lines).Kcal)
	return out + BesideText(nil, done.Beside), nil
}

func rowNumber(lines []models.MealLine, c rowChange) (int, error) {
	if c.Row >= 1 && c.Row <= len(lines) {
		return c.Row - 1, sameRow(lines, c)
	}
	if c.Row == 0 {
		if at, found := portion.Named(lineNames(lines), c.Name); found {
			return at, nil
		}
	}
	return 0, fmt.Errorf("строки %d в записи нет, в ней:\n%s", c.Row, LinesText(lines))
}

func sameRow(lines []models.MealLine, c rowChange) error {
	if strings.TrimSpace(c.Of) == "" {
		return nil
	}
	written := lines[c.Row-1].Name
	if _, same := portion.Named([]string{written}, c.Of); same {
		return nil
	}
	if at, found := portion.Named(lineNames(lines), c.Of); found {
		return fmt.Errorf(otherRow, c.Row, written, lines[at].Name, at+1)
	}
	return fmt.Errorf(noSuchRow, c.Of, LinesText(lines))
}

func (s Scope) changedRows(lines []models.MealLine, in mealEdit) ([]foodRow, error) {
	changes := map[int]rowChange{}
	for _, c := range in.Changes {
		at, err := rowNumber(lines, c)
		if err != nil {
			return nil, err
		}
		if _, twice := changes[at]; twice {
			return nil, fmt.Errorf("строка %d изменена дважды: собери её изменения в одно", at+1)
		}
		changes[at] = c
	}
	for at, c := range changes {
		if err := splitting(lines[at], at, c, in.Add); err != nil {
			return nil, err
		}
	}
	var rows []foodRow
	for i, l := range lines {
		c, changed := changes[i]
		if changed && c.Remove {
			continue
		}
		row := foodRow{item: recordedItem(l), settled: true, derived: changed && c.Grams > 0 && !s.heard(c.Grams)}
		if l.Item != nil {
			row.before = l.Item.Appraisal
		}
		if row.item.Appraisal == nil {
			row.settled = false
		}
		switch {
		case changed:
			row.exact = s.named(c.foodArgs)
			if c.Name != "" && !sameText(c.Name, l.Name) {
				c.Name = s.asHeCalls(portion.WithoutUnsaid(c.Name, s.saidWith(lines)), cmp.Or(c.Brand, row.item.Brand))
			}
			if c.Part != "" && row.item.Appraisal != nil {
				if err := row.changePart(l, c, s.partWeight(l, c)); err != nil {
					return nil, err
				}
				break
			}
			c = s.weighedChange(l, c)
			if err := row.change(l, c); err != nil {
				return nil, err
			}
			row.told.Partial = !onlyMeasure(row.changed(c)) && row.told.Weight() > 0
			row.told.Phrase = s.phraseWith(row.told)
		case in.Direction != "":
			row.review(l, "")
		case in.Recheck:
			row.review(l, "")
			row.carry(l)
			row.again = true
		}
		rows = append(rows, row)
	}
	for _, a := range in.Add {
		a.Name = portion.WithoutUnsaid(a.Name, s.saidWith(lines))
		row, err := s.newRow(a)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (s Scope) saidWith(lines []models.MealLine) string {
	return s.toldAbout() + "\n" + strings.Join(lineNames(lines), "\n")
}

func (s Scope) weighedChange(l models.MealLine, c rowChange) rowChange {
	line := portion.Line{Name: l.Name, Amount: c.Amount}
	if told, found := s.measured(line); found && c.Grams == 0 && onlyMeasure(line) {
		c.Grams = told.Weight()
	}
	return c
}

func (r *foodRow) changed(c rowChange) portion.Line {
	line := r.line()
	line.Amount = c.Amount
	return line
}

func (r *foodRow) review(l models.MealLine, want appraise.Direction) {
	r.was, r.want, r.settled = &appraise.Before{Grams: l.Grams, Kcal: l.Kcal, Why: l.Basis}, want, false
	if l.Weighed {
		r.told.Grams = l.Grams
	}
}

func (r *foodRow) change(l models.MealLine, c rowChange) error {
	want, err := directionOf(c.Direction)
	if err != nil {
		return err
	}
	other, another := c.Name != "" && !sameText(c.Name, r.item.Name), c.Name != "" && !portion.Refines(c.Name, r.item.Name)
	if other {
		if r.before != nil {
			renamed := *r.before
			renamed.FoodFrom = ""
			r.before = &renamed
		}
		r.item.Name, r.item.English, r.item.Generic, r.item.Group, r.item.State, r.item.Food = strings.TrimSpace(c.Name), c.English, "", "", "", ""
	}
	if mark := strings.TrimSpace(c.Brand); mark != "" && !strings.EqualFold(mark, r.item.Brand) {
		r.item.Brand, r.item.Label, r.item.Per100, other, another = mark, models.ProductLabel{}, nil, true, true
	}
	if c.Amount != "" {
		r.item.Amount = strings.TrimSpace(c.Amount)
	}
	r.item.Cafe = r.item.Cafe || c.Cafe
	r.search = c.Search
	c.foodArgs.Name = r.item.Name
	if r.recipe, err = c.composition(); err != nil {
		return err
	}
	was := r.item.Appraisal
	only := onlyMeasure(r.changed(c))
	partial := !only && (c.Grams > 0 || r.recipe != nil)
	samePortion := !other && c.Grams == 0 && c.Amount == "" && r.recipe == nil && want == ""
	if samePortion {
		r.carry(l)
	}
	switch {
	case c.Recheck || c.Search || want != "" || was == nil || other && r.recipe == nil || partial:
		r.review(l, want)
		r.again = samePortion && !c.Search
		weight := r.told.Grams
		r.told = c.stated()
		if samePortion {
			r.told.Grams = weight
		}
		if another && want == "" {
			r.was = nil
		}
		if partial && r.recipe == nil && was != nil && !other {
			r.recipe = compositionOf(*was)
		}
		if r.recipe != nil && c.Grams > 0 && only {
			r.settle(weighed(*r.recipe, c.Grams))
		}
	case c.Grams > 0 || c.Kcal > 0 || r.recipe != nil:
		r.settle(renumbered(*was, r.recipe, c))
	case c.Amount != "":
		r.review(l, "")
		r.told = appraise.Told{}
	}
	r.told.Named = nutrientsOf(r.exact)
	return nil
}

func renumbered(was models.Appraisal, recipe *models.Appraisal, c rowChange) models.Appraisal {
	out := was
	if recipe != nil {
		out.Kcal, out.Protein, out.Fat, out.Carbs, out.Fiber, out.Alcohol, out.Source = recipe.Kcal, recipe.Protein, recipe.Fat, recipe.Carbs, recipe.Fiber, recipe.Alcohol, recipe.Source
	}
	if c.Grams > 0 {
		out = weighed(out, c.Grams)
	}
	if from := strings.TrimSpace(c.From); from != "" {
		out.Why = from
	}
	if c.Kcal > 0 && c.Protein == 0 && c.Fat == 0 && c.Carbs == 0 {
		k := c.Kcal / (out.Grams * out.Kcal / 100)
		if out.Weighed || out.Source == "" && recipe == nil && k > recipeLeast && k < recipeMost {
			return energised(out, c.Kcal*100/out.Grams)
		}
		out.Grams, out.Low, out.High = out.Grams*k, out.Low*k, out.High*k
	}
	return out
}

func energised(a models.Appraisal, kcal float64) models.Appraisal {
	if a.Kcal > 0 {
		k := kcal / a.Kcal
		a.Kcal, a.Protein, a.Fat, a.Carbs, a.Fiber, a.Alcohol = kcal, a.Protein*k, a.Fat*k, a.Carbs*k, a.Fiber*k, a.Alcohol*k
	}
	return a
}

func reach(rows []foodRow, total float64) error {
	fixed, free := 0.0, 0.0
	for _, r := range rows {
		kcal := r.item.Appraisal.Grams * r.item.Appraisal.Kcal / 100
		if r.fixedKcal() {
			fixed += kcal
		} else {
			free += kcal
		}
	}
	if free <= 0 || total <= fixed {
		return fmt.Errorf("итог %.0f ккал не сходится с весами, которые он назвал сам: они дают %.0f ккал. Скажи ему об этом или уточни строки", total, fixed)
	}
	k := (total - fixed) / free
	for i, r := range rows {
		if r.fixedKcal() {
			continue
		}
		out := *r.item.Appraisal
		out.Grams, out.Low, out.High = out.Grams*k, out.Low*k, out.High*k
		out.WeightFrom = weightTotal
		rows[i].settle(out)
	}
	return nil
}
