package tools

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	brandLookupTimeout = 90 * time.Second
	thousand           = 1000
	derivedSpread      = 0.15
	sameRecipe         = "состав как в записи %s"
	brandAbsent        = "Страница «%s» в интернете не нашлась, строка оценена без неё."
	brandUnsaid        = "Марки «%s» нет ни в словах Павла, ни на фото, поэтому страница не искалась и строка оценена как обычная еда. Он назвал её иначе — исправь строку через edit_meal и передай в brand его слово."
	brandUnfinished    = "Поиск страницы «%s» не закончился, строка оценена без неё."
	notMeasured        = "не записано: оценить порции сейчас не получилось (%w). Попробуй ещё раз тем же вызовом"
)

var phraseEnd = regexp.MustCompile(`[!?;\n]+|\.(?:\s|$)`)

type foodRow struct {
	item    models.MealItem
	told    appraise.Told
	recipe  *models.Appraisal
	known   *models.KnownDish
	was     *appraise.Before
	want    appraise.Direction
	settled bool
	again   bool
	search  bool
	derived bool
	exact   map[string]float64
	part    *appraise.Part

	before   *models.Appraisal
	judged   bool
	recalled string
	borrowed string
}

func sourcePage(from string) string {
	for _, word := range strings.Fields(from) {
		if strings.HasPrefix(word, "http://") || strings.HasPrefix(word, "https://") {
			return strings.Trim(word, ".,;)»\"")
		}
	}
	return ""
}

func (a foodArgs) composition() (*models.Appraisal, error) {
	if a.Per100.Kcal <= 0 {
		return nil, nil
	}
	out := models.Appraisal{Kcal: a.Per100.Kcal, Protein: a.Per100.Protein, Fat: a.Per100.Fat, Carbs: a.Per100.Carbs, Fiber: a.Per100.Fiber, Alcohol: a.Per100.Alcohol, Why: strings.TrimSpace(a.From), Source: sourcePage(a.From)}
	if faults := appraise.Impossible(out); len(faults) > 0 {
		return nil, fmt.Errorf("%s: per_100 так не бывает: %s. Проверь, на сколько граммов даны эти числа", a.Name, strings.Join(faults, "; "))
	}
	return &out, nil
}

func (a foodArgs) stated() appraise.Told {
	out := appraise.Told{Grams: a.Grams, Kcal: a.Kcal}
	if a.Grams > 0 {
		out.From = strings.TrimSpace(a.From)
	}
	return out
}

func (s Scope) heard(figure float64) bool {
	said := s.hisWords()
	if s.Recognized != nil {
		said += "\n" + s.Recognized()
	}
	return heardIn(said, figure)
}

func (s Scope) hisWords() string {
	return strings.Join([]string{s.Asked, s.Earlier, s.Said}, "\n")
}

func (s Scope) toldAbout() string {
	said := []string{s.Asked, s.JustBefore, s.Earlier}
	if s.Recognized != nil {
		said = append(said, s.Recognized())
	}
	return strings.Join(said, "\n")
}

func (s Scope) measured(line portion.Line) (appraise.Told, bool) {
	tables, err := portion.DefaultTables()
	if err != nil {
		s.logger().Warn("таблицы порций", zap.Error(err))
		return appraise.Told{}, false
	}
	said, poured, found := tables.Measured(line)
	switch {
	case !found || !tables.Quotes(line.Amount, s.hisWords()):
		return appraise.Told{}, false
	case said.Grams > 0:
		return appraise.Told{Grams: said.Grams}, true
	}
	return appraise.Told{ML: said.ML, Poured: poured}, true
}

func (s Scope) newRow(a foodArgs) (foodRow, error) {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return foodRow{}, errors.New("у каждой еды нужен name")
	}
	if a.Grams < 0 || a.Kcal < 0 || a.Protein < 0 || a.Fat < 0 || a.Carbs < 0 {
		return foodRow{}, fmt.Errorf("%s: числа не бывают отрицательными", name)
	}
	row := foodRow{
		item: models.MealItem{Name: name, English: a.English, Brand: strings.TrimSpace(a.Brand), Amount: strings.TrimSpace(a.Amount), Cafe: a.Cafe},
		told: a.stated(), derived: a.Grams > 0 && !s.heard(a.Grams), search: a.Search,
	}
	if told, found := s.measured(row.line()); found && a.Grams == 0 {
		row.told.Grams, row.told.ML, row.told.Poured = told.Grams, told.ML, told.Poured
	}
	row.item.Brand = s.markHeSaid(row.item.Brand, name)
	row.item.Name = s.asHeCalls(row.item.Name, row.item.Brand)
	row.exact = s.named(a)
	row.told.Named = nutrientsOf(row.exact)
	only := onlyMeasure(row.line())
	row.told.Partial = !only && row.told.Weight() > 0
	row.told.Phrase = s.phraseWith(row.told)
	var err error
	if row.recipe, err = a.composition(); err != nil {
		return row, err
	}
	if row.recipe != nil && row.told.Weight() > 0 && only {
		row.settle(weighed(*row.recipe, row.told.Weight()))
	}
	return row, nil
}

func (r *foodRow) line() portion.Line {
	return portion.Line{Name: r.item.Name, English: r.item.English, Amount: r.item.Amount}
}

func onlyMeasure(line portion.Line) bool {
	tables, err := portion.DefaultTables()
	return err != nil || tables.OnlyMeasure(line)
}

func (s Scope) phraseWith(told appraise.Told) string {
	figure := cmp.Or(told.Grams, told.ML)
	tables, err := portion.DefaultTables()
	if figure <= 0 || err != nil {
		return ""
	}
	for _, text := range []string{s.Asked, s.Earlier, s.Said} {
		for _, phrase := range phraseEnd.Split(text, -1) {
			numbers := tables.Numbers(phrase)
			if slices.Contains(numbers, figure) || slices.Contains(numbers, figure/thousand) {
				return strings.TrimSpace(phrase)
			}
		}
	}
	return ""
}

func compositionOf(a models.Appraisal) *models.Appraisal {
	return &models.Appraisal{Kcal: a.Kcal, Protein: a.Protein, Fat: a.Fat, Carbs: a.Carbs, Fiber: a.Fiber, Alcohol: a.Alcohol, Why: a.Why, Source: a.Source}
}

func weighed(recipe models.Appraisal, grams float64) models.Appraisal {
	recipe.Grams, recipe.Low, recipe.High, recipe.Weighed = grams, grams, grams, true
	return recipe
}

func (r *foodRow) settle(as models.Appraisal) {
	if as.Weighed && r.derived {
		as.Weighed, as.Low, as.High = false, as.Grams*(1-derivedSpread), as.Grams*(1+derivedSpread)
	}
	r.item.Appraisal, r.settled, r.judged = &as, true, true
}

func (r *foodRow) sheetRow() appraise.Row {
	pieceFact, most := r.unprintedPiece()
	out := appraise.Row{
		Name: r.item.Name, Said: r.item.Amount, Brand: r.item.Brand, Flags: r.item.Flags, Told: r.told, Recipe: r.recipe, Was: r.was, Want: r.want, Part: r.part,
		Facts: facts(labelFact(r.item.Label, r.item.Per100), knownFact(r.known), r.referenceFact(), r.singleFact(), pieceFact), Most: most,
	}
	out.Web = r.recipe == nil && r.item.Label.Source == "" && r.known == nil && r.item.Brand != ""
	out.Packed = r.item.Label.Pack > 0 || r.item.Label.Piece > 0
	return out
}

const (
	noPieceWeight = "веса одной штуки нигде не напечатано: оцени одну обычную штуку такого вида, вес упаковки и порцию из нескольких штук за штуку не принимай"
	oneWeighs     = "справочник: одна штука, «%s», весит %.0f–%.0f г"
	notAbout      = "; про «%s» в нём не сказано"
	pieceSpread   = 3
)

func countedByPiece(a portion.Amount) bool {
	return a.Count > 0 && !a.Bare && a.Unweighed() && a.Unit != portion.UnitPack
}

func (r *foodRow) unprintedPiece() (string, float64) {
	label := r.item.Label
	if r.item.Brand == "" && label.Source == "" || label.Piece > 0 || label.Pieces > 1 || r.told.Weight() > 0 || r.told.Kcal > 0 {
		return "", 0
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return "", 0
	}
	counted := tables.ParseAmount(r.item.Amount)
	if !countedByPiece(counted) {
		return "", 0
	}
	for _, named := range []string{r.item.Name, label.Title} {
		if piece, ok := tables.PieceWeight(named, r.item.Brand, counted.Unit); ok {
			return noPieceWeight, counted.Count * piece * pieceSpread
		}
	}
	return noPieceWeight, counted.Count * label.Pack
}

func (r *foodRow) referenceFact() string {
	if r.recipe != nil || r.item.Brand != "" || r.item.Label.Source != "" {
		return ""
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return ""
	}
	dish, found := tables.Reference(r.item.Name)
	if !found {
		return ""
	}
	fact := fmt.Sprintf("справочник, «%s»: на 100 г %s", dish.NameRU, compositionWords(dish.Per100))
	if without := portion.Lacking(r.item.Name); without != "" && portion.Lacking(dish.NameRU) == "" {
		fact += fmt.Sprintf(notAbout, without)
	}
	return fact
}

func (r *foodRow) singleFact() string {
	if r.item.Label.Piece > 0 || r.told.Weight() > 0 || r.told.Kcal > 0 {
		return ""
	}
	tables, err := portion.DefaultTables()
	if err != nil || !countedByPiece(tables.ParseAmount(r.item.Amount)) {
		return ""
	}
	dish, found := tables.Single(r.item.Name)
	if !found {
		return ""
	}
	return fmt.Sprintf(oneWeighs, dish.NameRU, dish.Low, dish.High)
}

func compositionWords(per100 map[string]float64) string {
	words := fmt.Sprintf("%.0f ккал, Б %.1f, Ж %.1f, У %.1f", per100[portion.Kcal], per100[portion.Protein], per100[portion.Fat], per100[portion.Carbs])
	if spirit := per100[portion.Alcohol]; spirit > 0 {
		words += fmt.Sprintf(", спирт %.1f", spirit)
	}
	return words
}

func (r *foodRow) recall(photos string) bool {
	known := r.known
	if r.was != nil || r.recipe != nil || known == nil || known.Appraisal == nil || !sameNotes(r.item.Flags, known.Flags) || outsidePhysics(*known.Appraisal) ||
		r.item.Label.Source != "" && !samePage(r.item.Label, known.Label) {
		return false
	}
	recalled, ok := r.sheetRow().Recalled(*known.Appraisal, r.sameTelling(*known, photos))
	if !ok {
		return false
	}
	if math.Round(recalled.Grams) != math.Round(known.Appraisal.Grams) {
		recalled.Why = fmt.Sprintf(sameRecipe, dayWords(known.Date))
	}
	r.item.Generic, r.recalled = known.Generic, known.Date
	r.settle(recalled)
	return true
}

func (r *foodRow) sameTelling(known models.KnownDish, photos string) bool {
	if !sameText(r.item.Amount, known.Said) {
		return false
	}
	return r.item.Amount != "" || !known.Weighed && !portion.Mentions(r.item.Name, portion.ContentWords(photos))
}

func (r *foodRow) borrow() {
	known := r.known
	if known == nil || known.Appraisal == nil || r.was != nil || r.part != nil || r.recipe != nil || r.item.Brand != "" || r.item.Label.Source != "" ||
		!sameNotes(r.item.Flags, known.Flags) || outsidePhysics(*known.Appraisal) || !onlyMeasure(r.line()) {
		return
	}
	r.recipe, r.borrowed = compositionOf(*known.Appraisal), known.Date
}

func (s Scope) measure(ctx context.Context, rows []foodRow, want appraise.Direction) ([]string, error) {
	notes := s.findPages(ctx, rows)
	var asked []int
	sheet := appraise.Sheet{Earlier: s.Earlier, Said: s.Asked, Want: want}
	if s.Recognized != nil {
		sheet.Photos = s.Recognized()
	}
	for i := range rows {
		if rows[i].settled || rows[i].recall(s.photos()) {
			continue
		}
		rows[i].borrow()
		asked = append(asked, i)
		sheet.Rows = append(sheet.Rows, rows[i].sheetRow())
	}
	if len(asked) > 0 {
		portions, err := s.Appraise(ctx, sheet)
		if err != nil {
			return nil, fmt.Errorf(notMeasured, err)
		}
		for k, i := range asked {
			if portions[k].Plain != "" && rows[i].item.Label.Source == "" {
				rows[i].item.Generic = portions[k].Plain
			}
			rows[i].settle(portions[k].Appraisal)
		}
	}
	notes = append(notes, keepAgreed(rows)...)
	notes = append(notes, keepNamed(rows)...)
	s.attribute(rows)
	return notes, nil
}

func (s Scope) findPages(ctx context.Context, rows []foodRow) []string {
	if s.Brands == nil {
		return nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		s.logger().Warn("таблицы порций", zap.Error(err))
		return nil
	}
	var queries []brand.Query
	var at []int
	for i := range rows {
		r := &rows[i]
		if r.settled || r.recipe != nil || r.item.Brand == "" || r.item.Label.Source != "" && !r.search {
			continue
		}
		query, sized := s.brandQuery(tables, r.item.Name, r.item.Amount, r.item.Brand)
		if !sized && r.keepPage() {
			continue
		}
		query.Fresh = r.search
		r.item.Label.Sized = sized
		queries, at = append(queries, query), append(at, i)
	}
	if len(queries) == 0 {
		return nil
	}
	timeout := s.BrandTimeout
	if timeout <= 0 {
		timeout = brandLookupTimeout
	}
	lookup, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var notes []string
	for k, found := range s.Brands.FindAll(lookup, queries) {
		it := &rows[at[k]].item
		switch {
		case found.OK:
			it.Label, it.Per100 = labelOf(found.Food, it.Label.Sized)
		case errors.Is(found.Err, brand.ErrNotSaid):
			notes = append(notes, fmt.Sprintf(brandUnsaid, it.Brand))
		case errors.Is(found.Err, brand.ErrNotBrand):
			continue
		case found.Err == nil:
			notes = append(notes, fmt.Sprintf(brandAbsent, markedName(*it)))
		default:
			s.logger().Warn("страница продукта", zap.String("brand", it.Brand), zap.String("product", it.Name), zap.Error(found.Err))
			notes = append(notes, fmt.Sprintf(brandUnfinished, markedName(*it)))
		}
	}
	return notes
}

func (r *foodRow) keepPage() bool {
	k := r.known
	if k == nil || k.Appraisal == nil || k.Label.Source == "" || !strings.Contains(k.Appraisal.FoodFrom, k.Label.Source) || k.Label.Pack <= 0 && k.Label.Piece <= 0 ||
		r.search || r.was != nil || !sameText(r.item.Brand, k.Brand) || !sameNotes(r.item.Flags, k.Flags) || outsidePhysics(*k.Appraisal) {
		return false
	}
	a := *k.Appraisal
	r.item.Label = k.Label
	r.item.Per100 = map[string]float64{portion.Kcal: a.Kcal, portion.Protein: a.Protein, portion.Fat: a.Fat, portion.Carbs: a.Carbs, portion.Fiber: a.Fiber, portion.Alcohol: a.Alcohol}
	maps.DeleteFunc(r.item.Per100, func(key string, v float64) bool { return v == 0 && (key == portion.Fiber || key == portion.Alcohol) })
	return true
}

func markedName(it models.MealItem) string {
	if strings.Contains(strings.ToLower(it.Name), strings.ToLower(it.Brand)) {
		return it.Name
	}
	return it.Brand + " " + it.Name
}

func (s Scope) brandQuery(tables *portion.Tables, name, amount, mark string) (brand.Query, bool) {
	size, counted := tables.SizeNames(amount), tables.ParseAmount(amount)
	heard := s.Said
	if s.Recognized != nil {
		heard += "\n" + s.Recognized()
	}
	said := brand.Written(mark, heard)
	if said == "" {
		said = mark
	}
	sizes, resizing := tables.ServingSizes(name + " " + amount)
	return brand.Query{
		Brand: mark, Said: said, Product: strings.Join(append([]string{name}, size...), " "), Message: heard, Place: s.Place,
		Sizes: sizes, Resizing: resizing,
		Counted:   countedByPiece(counted),
		Unweighed: counted.Unweighed(),
	}, len(size) > 0 || len(tables.SizeNames(name)) > 0
}

func labelOf(food models.BrandFood, sized bool) (models.ProductLabel, map[string]float64) {
	per100 := map[string]float64{portion.Kcal: food.Kcal, portion.Protein: food.Protein, portion.Fat: food.Fat, portion.Carbs: food.Carbs}
	if food.Fiber > 0 {
		per100[portion.Fiber] = food.Fiber
	}
	if food.Alcohol > 0 {
		per100[portion.Alcohol] = food.Alcohol
	}
	return models.ProductLabel{
		Title: food.Title, Pack: math.Max(0, food.PackGrams), Piece: math.Max(0, food.PieceGrams), Pieces: math.Max(0, float64(food.Pieces)), Source: food.Source, Sized: sized,
	}, per100
}

func labelFact(label models.ProductLabel, per100 map[string]float64) string {
	if label.Source == "" {
		return ""
	}
	fact := fmt.Sprintf("страница продукта «%s»: на 100 г %s", label.Title, compositionWords(per100))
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
	fact := fmt.Sprintf("прежняя запись той же еды, %s: %.0f г, %.0f ккал", dayWords(known.Date), known.Grams, known.Kcal)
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
