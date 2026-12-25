package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type Brands interface {
	FindAll(ctx context.Context, queries []brand.Query) []brand.Found
}

const (
	brandLookupTimeout = 90 * time.Second
	oneOfIt            = 1
	pairOfThem         = 2
	unclearWords       = "unclear words"
	unclearRule        = "ещё не записано: в базе блюд нет слов у строк: %s. Если это марка, сеть или название с упаковки — добавь этой строке brand и brand_said; если в слове опечатка — исправь name; если это обычная еда — оставь как есть. Остальные строки не меняй и вызови log_meal ещё раз со всеми строками"
)

func (s FormScope) brandTimeout() time.Duration {
	if s.BrandTimeout > 0 {
		return s.BrandTimeout
	}
	return brandLookupTimeout
}

func (s FormScope) logger() *zap.Logger {
	if s.Log != nil {
		return s.Log
	}
	return zap.NewNop()
}

func (s FormScope) unsaid(tables *portion.Tables, amount string) string {
	if strings.TrimSpace(s.Said) == "" {
		return ""
	}
	said := append(tables.Numbers(s.Said), oneOfIt)
	for _, v := range portion.Figures(amount) {
		if !slices.Contains(said, v) {
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
	return ""
}

func (s FormScope) amountSaid(name, amount string, recorded []string) (string, error) {
	amount = strings.TrimSpace(amount)
	if amount == "" || strings.TrimSpace(s.Said) == "" {
		return amount, nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return "", err
	}
	if figure := s.unsaid(tables, amount); figure != "" {
		return "", fmt.Errorf("%s: в словах Павла нет числа %s; в amount идут только его слова", name, figure)
	}
	amount = tables.OwnAmount(amount, name)
	if _, of, each := tables.PerEach(amount); each && of == 0 {
		return "", fmt.Errorf("%s: допиши в amount, на сколько штук: «%s»", name, tables.EachOf(amount, pairOfThem))
	}
	others := slices.Clone(recorded)
	if at, ok := portion.Named(recorded, name); ok {
		others = slices.Delete(others, at, at+1)
	}
	var kept string
	for _, message := range []string{s.Asked, s.Said} {
		if strings.TrimSpace(message) == "" {
			continue
		}
		if spoken := tables.Spoken(amount, name, "", others, message); len(spoken) > len(kept) {
			kept = spoken
		}
	}
	if kept == "" {
		return "", fmt.Errorf("%s: про эту еду Павел не говорил «%s»; в amount идут только его слова о ней, дословно. Сам сказал «меньше» или «больше» — передай verdict, иначе эту строку не трогай", name, amount)
	}
	return kept, nil
}

func (s FormScope) revisionSaid(in reviseArgs) error {
	if strings.TrimSpace(s.Said) == "" {
		return nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return err
	}
	figures := []float64{in.TotalKcal}
	var multiples []float64
	for _, it := range in.Items {
		if it.Like != nil {
			if !s.repairs(it.Name, *it.Like) {
				multiples = append(multiples, it.Like.Pieces, it.Like.Times)
			}
			continue
		}
		figures = append(figures, it.Grams)
	}
	said := tables.Numbers(s.Said)
	for _, v := range figures {
		if v > 0 && !slices.Contains(said, v) {
			return fmt.Errorf("в словах Павла нет числа %s: grams и total_kcal — только числа, которые он назвал. Сравнил с другой едой — передай like с тем, что он сказал, граммы посчитает код; без чисел и сравнения — verdict", strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	for _, v := range multiples {
		if v > 0 && !multipleSaid(said, v) {
			return fmt.Errorf("в словах Павла нет числа %s: в like.pieces и like.times идёт только то, что он сказал («как четыре», «вдвое», «половина», «на треть больше»)", strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	return nil
}

const (
	repairLeast = 0.05
	repairMost  = 20
	repairHint  = "код прочитал эти слова так же, как в прошлый раз. Если по его словам съедено другое количество, поправь так: revise_meal с items [{name: «%s», like: {name: «%s», times: во сколько раз меньше или больше записанного}}]"
)

func (s FormScope) repairs(name string, like likeArgs) bool {
	_, same := portion.Named([]string{name}, like.Name)
	return same && like.Pieces == 0 && like.Times >= repairLeast && like.Times <= repairMost && s.Desk.misreads(name)
}

const (
	unseenRecord       = "Павел написал свои слова раньше, чем увидел эту запись, оценить её числа он ещё не мог. verdict — только его оценка того, что он уже видел. Слова о размере передай в amount нужной строки; если строки посчитаны по его словам, ничего больше не меняй и ответь ему"
	judgedAlready      = "%s: по этим словам Павла уже пересчитано, следующий шаг — только после его нового ответа. Остальное, что он назвал, исправь и ответь ему"
	wholeRecord        = "вся запись"
	compositionSettled = "%s: состав этой строки в этом ответе уже меняли, больше не меняй; скажи Павлу, чей состав взят"
)

var compositionRounds = []string{"composition 1 ", "composition 2 "}

func (in reviseArgs) judged() (whole bool, items []string) {
	for _, it := range in.Items {
		if it.Verdict != "" {
			items = append(items, it.Name)
		}
	}
	return in.Verdict != "", items
}

func (s FormScope) judgedBySight(ctx context.Context, record string, in reviseArgs) error {
	whole, items := in.judged()
	if s.Told.IsZero() || !whole && len(items) == 0 {
		return nil
	}
	open := s.opened(ctx, record)
	if open.MadeAt.After(s.Told) {
		return errors.New(unseenRecord)
	}
	wholeMoved, moved := s.judgedNow(open)
	if whole && wholeMoved {
		return fmt.Errorf(judgedAlready, wholeRecord)
	}
	for _, item := range items {
		if at, same := portion.Named(moved, item); same {
			return fmt.Errorf(judgedAlready, moved[at])
		}
	}
	return nil
}

func (s FormScope) judgedNow(open models.OpenEstimate) (whole bool, items []string) {
	if s.Told.IsZero() {
		return false, nil
	}
	for _, v := range open.Verdicts {
		switch {
		case !v.At.After(s.Told):
		case v.Item == "":
			whole = true
		case v.Verdict == string(portion.VerdictItem):
			items = append(items, v.Item)
		}
	}
	return whole, items
}

const recordDropped = "Запись #%s удалена целиком, в ней больше нет строк. Было: %s."

const (
	multipleTolerance = 0.01
	movedAtLeast      = 0.5
	recordRefLength   = 8
)

func multipleSaid(said []float64, v float64) bool {
	near := func(x float64) bool {
		return slices.ContainsFunc(said, func(s float64) bool { return math.Abs(s-x) < multipleTolerance })
	}
	part := math.Abs(v - 1)
	return v == 1 || near(v) || part > 0 && part < 1 && near(part)
}

type likeArgs struct {
	Name   string  `json:"name"`
	Pieces float64 `json:"pieces"`
	Times  float64 `json:"times"`
	Volume bool    `json:"volume"`
}

type recordedMeal struct {
	id        string
	positions []portion.Position
	kcal      []float64
}

func (s FormScope) recorded(ctx context.Context, ref string) (recordedMeal, error) {
	if s.Tasks == "" {
		return recordedMeal{}, errors.New("записи о еде недоступны")
	}
	client := tasksclient.New(s.Tasks)
	var record tasksclient.Record
	var err error
	if strings.TrimSpace(ref) != "" {
		now := time.Now()
		if s.Now != nil {
			now = s.Now()
		}
		record, err = findRecord(ctx, client, tasksclient.RecordMeal, ref, now)
	} else {
		open, found, openErr := s.Core.OpenEstimate(ctx, s.ChatID)
		switch {
		case openErr != nil:
			return recordedMeal{}, openErr
		case !found:
			return recordedMeal{}, errors.New("за последние сутки записанной еды нет, назови номер записи в meal")
		}
		record, err = client.Record(ctx, tasksclient.RecordMeal, open.Record)
	}
	if err != nil {
		return recordedMeal{}, err
	}
	var meal tasksclient.Meal
	if err := json.Unmarshal(record.Data, &meal); err != nil {
		return recordedMeal{}, fmt.Errorf("запись %s: %w", record.ID, err)
	}
	out := recordedMeal{id: record.ID}
	for _, it := range meal.Items {
		out.positions = append(out.positions, portion.Position{Name: it.Name, Grams: it.Grams, Basis: it.Basis})
		out.kcal = append(out.kcal, math.Round(it.Nutrients[portion.Kcal]))
	}
	return out, nil
}

func (m recordedMeal) names() []string {
	names := make([]string, len(m.positions))
	for i, p := range m.positions {
		names[i] = p.Name
	}
	return names
}

func (m recordedMeal) compare(name string, like likeArgs) (string, portion.Compared, error) {
	target, ok := portion.Named(m.names(), name)
	if !ok {
		return "", portion.Compared{}, fmt.Errorf("в записи нет «%s», там: %s", name, strings.Join(m.names(), "; "))
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return "", portion.Compared{}, err
	}
	compared, err := tables.Compare(m.positions, target, portion.Comparison{Name: like.Name, Pieces: like.Pieces, Times: like.Times, Volume: like.Volume})
	if err != nil {
		return "", portion.Compared{}, fmt.Errorf("%s не пересчитано: %w", m.positions[target].Name, err)
	}
	return m.positions[target].Name, compared, nil
}

func (m recordedMeal) changes(rows []models.MealRow, how map[string]string, verdict string, misread func(string) bool) string {
	var lines []string
	taken := make([]bool, len(m.positions))
	for _, row := range rows {
		for i, was := range m.positions {
			if taken[i] || was.Name != row.Name {
				continue
			}
			taken[i] = true
			note := how[row.Name]
			switch {
			case math.Abs(row.Grams-was.Grams) >= movedAtLeast || math.Abs(row.Kcal-m.kcal[i]) >= movedAtLeast:
				line := fmt.Sprintf("%s: было %s г, %s ккал → стало %s г, %s ккал", row.Name, figure(was.Grams), figure(m.kcal[i]), figure(row.Grams), figure(row.Kcal))
				if note != "" {
					line += " (" + note + ")"
				}
				lines = append(lines, line)
			case note != "" && misread(row.Name):
				lines = append(lines, fmt.Sprintf("%s: осталось %s г, %s ккал — "+repairHint, row.Name, figure(row.Grams), figure(row.Kcal), row.Name, row.Name))
			case note != "":
				lines = append(lines, fmt.Sprintf("%s: осталось %s г, %s ккал — %s выходит столько же, строка уже верна", row.Name, figure(row.Grams), figure(row.Kcal), note))
			}
			break
		}
	}
	if len(lines) == 0 && verdict != forms.VerdictRight {
		return "Граммы и калории позиций не изменились."
	}
	return strings.Join(lines, "\n")
}

func (s FormScope) revise(ctx context.Context, in reviseArgs) (models.MealRevision, []string, error) {
	if err := s.revisionSaid(in); err != nil {
		return models.MealRevision{}, nil, err
	}
	before, unread := s.recorded(ctx, in.Meal)
	if err := s.judgedBySight(ctx, before.id, in); err != nil {
		return models.MealRevision{}, nil, err
	}
	req := models.MealRevise{Meal: in.Meal, Verdict: in.Verdict, TotalKcal: in.TotalKcal}
	how := map[string]string{}
	for _, it := range in.Items {
		amount, err := s.amountSaid(it.Name, it.Amount, before.names())
		if err == nil && it.Like == nil {
			err = s.gramsOfAnother(it.Name, it.Grams, before.names())
		}
		if err != nil {
			return models.MealRevision{}, nil, err
		}
		item := models.MealReviseItem{
			Name: it.Name, Verdict: it.Verdict, Grams: it.Grams, Amount: amount, Brand: strings.TrimSpace(it.Brand), Generic: strings.TrimSpace(it.Generic),
			PieceG: it.PieceG, PackG: it.PackG, Remove: it.Remove,
		}
		if item.Reread() {
			item.Verdict, item.Grams = "", 0
		}
		if at, ok := portion.Named(before.names(), item.Name); ok {
			was := before.positions[at]
			item.Name = was.Name
			if item.Generic != "" && was.Settled() && !s.Desk.ofAnother(was.Name) && !portion.Mentioned(item.Generic, s.Asked+"\n"+s.Said) {
				return models.MealRevision{}, nil, fmt.Errorf("%s: состав уже взят именно для этой еды (из базы или со страницы марки), а «%s» Павел не называл; вызови без generic", was.Name, item.Generic)
			}
			if item.Generic != "" && !slices.ContainsFunc(compositionRounds, func(round string) bool { return s.Desk.first(round + was.Name) }) {
				return models.MealRevision{}, nil, fmt.Errorf(compositionSettled, was.Name)
			}
			if item.Amount != "" {
				how[was.Name] = "по его словам «" + item.Amount + "»"
			}
		}
		if it.Like != nil {
			if unread != nil {
				return models.MealRevision{}, nil, fmt.Errorf("сравнение не посчитано, запись о еде не прочиталась: %w", unread)
			}
			name, compared, err := before.compare(it.Name, *it.Like)
			if err != nil {
				return models.MealRevision{}, nil, err
			}
			item = models.MealReviseItem{Name: name, Grams: compared.Grams}
			how[name] = compared.Words
		}
		req.Items = append(req.Items, item)
	}
	if unread == nil {
		req.Meal = before.id[:min(len(before.id), recordRefLength)]
	}
	gaps, err := s.searchMarked(ctx, before.id, in, req.Items)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	done, err := s.Core.ReviseMeal(ctx, s.ChatID, req)
	if err != nil {
		return models.MealRevision{}, nil, err
	}
	if unread == nil && before.id == done.Record {
		if done.Deleted {
			done.Answer = fmt.Sprintf(recordDropped, done.Number, strings.Join(before.names(), "; "))
		} else if report := before.changes(done.Rows, how, in.Verdict, s.Desk.misreads); report != "" {
			done.Answer += "\n" + report
		}
	}
	return done, gaps, nil
}

func (s FormScope) eaten(ctx context.Context, items []mealItemArgs) ([]models.MealItem, []string, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, nil, err
	}
	out := make([]models.MealItem, 0, len(items))
	var queries []brand.Query
	var branded []int
	var unclear []string
	names := make([]string, len(items))
	for i := range items {
		items[i].Name, items[i].Amount = figureOutOfName(items[i].Name, items[i].Amount, items[i].Brand+" "+items[i].BrandSaid)
		names[i] = items[i].Name
	}
	for i := range items {
		names[i] = tables.TitleOfSauce(names[i], slices.Delete(slices.Clone(names), i, i+1), s.Asked, s.Said)
		items[i].Name = names[i]
	}
	for i, it := range items {
		brandWords, others := it.Brand+" "+it.BrandSaid, slices.Delete(slices.Clone(names), i, i+1)
		bare, of, each := tables.PerEach(tables.OwnAmount(it.Amount, it.Name))
		it.Amount = bare
		it.Amount = tables.Spoken(it.Amount, it.Name, brandWords, others, s.Asked, s.Said)
		heard := tables.Heard(s.Asked, it.Name, brandWords, it.Amount, others)
		it.Amount = heard.Amount
		if each || it.Addition && heard.Each {
			it.Amount = tables.EachOf(it.Amount, cmp.Or(served(tables, items[:i], out), of))
		}
		for _, flag := range heard.Flags {
			if !slices.Contains(it.Flags, flag) {
				it.Flags = append(it.Flags, flag)
			}
		}
		if figure := s.unsaid(tables, it.Amount); figure != "" {
			return nil, nil, fmt.Errorf("%s: в словах Павла нет числа %s; в amount идут только его слова о количестве, дословно", it.Name, figure)
		}
		if unknown := tables.Unknown(it.Name); strings.TrimSpace(it.Brand) == "" && len(unknown) > 0 {
			unclear = append(unclear, fmt.Sprintf("«%s» (%s)", it.Name, strings.Join(unknown, ", ")))
		}
		out = append(out, models.MealItem{
			Name: strings.TrimSpace(it.Name), English: it.English, Brand: strings.TrimSpace(it.Brand + " " + it.BrandSaid), Amount: it.Amount, Addition: it.Addition, Group: it.Group, State: it.State, Flags: it.Flags, PieceG: it.PieceG, PackG: it.PackG,
		})
		if s.Brands != nil && strings.TrimSpace(it.Brand) != "" && strings.TrimSpace(it.BrandSaid) != "" {
			query, sized := s.brandQuery(tables, it.Name, it.Amount, it.Brand, it.BrandSaid)
			queries, branded = append(queries, query), append(branded, i)
			out[i].Label.Sized = sized
		}
	}
	if s.Brands != nil && len(unclear) > 0 && s.Desk.first(unclearWords) {
		return nil, nil, fmt.Errorf(unclearRule, strings.Join(unclear, "; "))
	}
	if len(queries) == 0 {
		return out, nil, nil
	}
	var gaps, nameless []string
	lookup, cancel := context.WithTimeout(ctx, s.brandTimeout())
	defer cancel()
	for k, found := range s.Desk.lookup(lookup, s.Brands, queries) {
		it := &out[branded[k]]
		if found.Err != nil {
			s.logger().Warn("марка не найдена из-за ошибки поиска", zap.String("brand", queries[k].Brand), zap.String("product", queries[k].Product), zap.Error(found.Err))
		}
		if errors.Is(found.Err, brand.ErrNotBrand) {
			continue
		}
		if !found.OK {
			it.Generic = strings.TrimSpace(items[branded[k]].Generic)
			if it.Generic == "" && len(tables.Unknown(it.Name)) == 0 {
				it.Generic = it.Name
			}
			if it.Generic == "" {
				nameless = append(nameless, it.Name)
			}
			gaps = append(gaps, brandGap(*it, queries[k].Said, found.Err))
			continue
		}
		it.Name, it.Generic = productName(it.Name, queries[k]), strings.TrimSpace(items[branded[k]].Generic)
		it.Label, it.Per100 = labelOf(found.Food, it.Label.Sized)
	}
	if len(nameless) > 0 {
		return nil, nil, fmt.Errorf("ещё не записано: состав этих марок из интернета не получен: %s. Добавь этим строкам generic — что это за обычный продукт без марки («бургер с говядиной», «кола») — и вызови log_meal ещё раз со всеми строками", strings.Join(nameless, "; "))
	}
	return out, gaps, nil
}

func served(tables *portion.Tables, before []mealItemArgs, read []models.MealItem) float64 {
	for i := len(before) - 1; i >= 0; i-- {
		if !before[i].Addition {
			return tables.ParseAmount(read[i].Amount).Count
		}
	}
	return 0
}

func (s FormScope) brandQuery(tables *portion.Tables, name, amount, official, said string) (brand.Query, bool) {
	size, counted := tables.SizeNames(amount), tables.ParseAmount(amount)
	return brand.Query{
		Brand: official, Said: said, Product: strings.Join(append([]string{name}, size...), " "), Message: s.Said,
		Counted: counted.Count > 0 && !counted.Bare && !counted.Stated() && counted.Unit != portion.UnitPack && !counted.Unit.Volumetric(),
	}, len(size) > 0 || len(tables.SizeNames(name)) > 0
}

func labelOf(food models.BrandFood, sized bool) (models.ProductLabel, map[string]float64) {
	per100 := map[string]float64{portion.Kcal: food.Kcal, portion.Protein: food.Protein, portion.Fat: food.Fat, portion.Carbs: food.Carbs}
	if food.Fiber > 0 {
		per100[portion.Fiber] = food.Fiber
	}
	return models.ProductLabel{
		Title: food.Title, Pack: math.Max(0, food.PackGrams), Piece: math.Max(0, food.PieceGrams), Pieces: math.Max(0, float64(food.Pieces)), Source: food.Source, Sized: sized,
	}, per100
}

func (s FormScope) searchMarked(ctx context.Context, record string, in reviseArgs, items []models.MealReviseItem) ([]string, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, err
	}
	var queries []brand.Query
	var at []int
	var words []string
	lines := s.opened(ctx, record).Lines
	for i, it := range in.Items {
		said := strings.TrimSpace(it.BrandSaid)
		if s.Brands == nil || strings.TrimSpace(it.Brand) == "" || said == "" || it.Remove || it.Like != nil {
			continue
		}
		amount := items[i].Amount
		for _, line := range lines {
			if amount == "" && line.Name == items[i].Name {
				amount = line.Said
			}
		}
		query, sized := s.brandQuery(tables, items[i].Name, amount, it.Brand, said)
		items[i].Brand, items[i].Label.Sized = strings.TrimSpace(it.Brand+" "+said), sized
		queries, at, words = append(queries, query), append(at, i), append(words, said)
	}
	if len(queries) == 0 {
		return nil, nil
	}
	lookup, cancel := context.WithTimeout(ctx, s.brandTimeout())
	defer cancel()
	var gaps []string
	for k, found := range s.Desk.lookup(lookup, s.Brands, queries) {
		it := &items[at[k]]
		switch {
		case found.OK:
			it.Label, it.Per100 = labelOf(found.Food, it.Label.Sized)
		case errors.Is(found.Err, brand.ErrNotBrand):
			gaps = append(gaps, it.Name+": это не марка, оставлен обычный продукт")
		default:
			gaps = append(gaps, brandGap(models.MealItem{Name: it.Name, Generic: it.Generic}, words[k], found.Err))
		}
	}
	return gaps, nil
}

func (s FormScope) gramsOfAnother(name string, grams float64, recorded []string) error {
	tables, err := portion.DefaultTables()
	if err != nil || grams <= 0 {
		return err
	}
	others := slices.Clone(recorded)
	if at, ok := portion.Named(recorded, name); ok {
		others = slices.Delete(others, at, at+1)
	}
	message := s.Said
	if slices.Contains(tables.Numbers(s.Asked), grams) {
		message = s.Asked
	}
	if other, foreign := tables.SaidOfAnother(grams, name, others, message); foreign {
		return fmt.Errorf("%s: %s г Павел сказал про «%s», а не про эту еду; передай amount с его словами о ней, а вес упаковки или штуки, если он неизвестен, — в pack_g или piece_g", name, figure(grams), other)
	}
	return nil
}

func productName(name string, q brand.Query) string {
	said := strings.TrimSpace(q.Said)
	if strings.Contains(strings.ToLower(name), strings.ToLower(said)) {
		return name
	}
	return strings.TrimSpace(said + " " + name)
}
