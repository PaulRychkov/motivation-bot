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
	"time"
	"unicode"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type Brands interface {
	FindAll(ctx context.Context, queries []brand.Query) []brand.Found
}

const (
	brandLookupTimeout = 90 * time.Second
	oneOfIt            = 1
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

type unfound struct {
	name string
	said string
	err  error
}

func (s FormScope) eaten(ctx context.Context, items []mealItemArgs, listed ...string) ([]models.MealItem, []unfound, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, nil, err
	}
	out := make([]models.MealItem, 0, len(items))
	var queries []brand.Query
	var branded []int
	names := make([]string, len(items))
	s.nameBrands(ctx, tables, items)
	for i := range items {
		items[i].BrandSaid = s.markAsWritten(items[i].Brand, items[i].BrandSaid)
		items[i].Name, items[i].Amount = figureOutOfName(items[i].Name, items[i].Amount, items[i].Brand+" "+items[i].BrandSaid)
		if portion.OnlyNamed(items[i].Amount, items[i].Name, items[i].Brand+" "+items[i].BrandSaid) {
			items[i].Amount = ""
		}
		names[i] = items[i].Name
	}
	besides := func(i int) []string { return append(slices.Delete(slices.Clone(names), i, i+1), listed...) }
	for i := range items {
		names[i] = tables.TitleOfSauce(names[i], besides(i), s.Asked, s.Said)
		items[i].Name = names[i]
	}
	for i, it := range items {
		brandWords, others := it.Brand+" "+it.BrandSaid, besides(i)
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
		out = append(out, models.MealItem{
			Name: strings.TrimSpace(it.Name), English: it.English, Brand: markWords(it.Brand, it.BrandSaid), Amount: it.Amount,
			Addition: it.Addition, Group: it.Group, State: it.State, Flags: it.Flags, Cafe: it.Cafe,
		})
		if s.Brands != nil && strings.TrimSpace(it.Brand) != "" && strings.TrimSpace(it.BrandSaid) != "" {
			query, sized := s.brandQuery(tables, it.Name, it.Amount, it.Brand, it.BrandSaid)
			queries, branded = append(queries, query), append(branded, i)
			out[i].Label.Sized = sized
		}
	}
	if len(queries) == 0 {
		return out, nil, nil
	}
	var missed []unfound
	lookup, cancel := context.WithTimeout(ctx, s.brandTimeout())
	defer cancel()
	for k, found := range s.Desk.lookup(lookup, s.Brands, queries) {
		it := &out[branded[k]]
		switch {
		case found.OK:
			it.Name = productName(tables, it.Name, queries[k])
			it.Label, it.Per100 = labelOf(found.Food, it.Label.Sized)
		case errors.Is(found.Err, brand.ErrNotBrand):
			it.Brand = ""
		default:
			if found.Err != nil {
				s.logger().Warn("марка не найдена из-за ошибки поиска", zap.String("brand", queries[k].Brand), zap.String("product", queries[k].Product), zap.Error(found.Err))
			}
			missed = append(missed, unfound{name: it.Name, said: queries[k].Said, err: found.Err})
		}
	}
	return out, missed, nil
}

func (s FormScope) nameBrands(ctx context.Context, tables *portion.Tables, items []mealItemArgs) {
	defer s.nameUnknown(tables, items)
	if s.ReadFood == nil {
		return
	}
	for _, food := range s.ReadFood(ctx) {
		said := writtenMark(food)
		for i, it := range items {
			if notUnderstood(it, food) {
				items[i] = asRead(food)
			}
			_, named := portion.Named([]string{items[i].Name}, food.Food)
			if said != "" && strings.TrimSpace(items[i].Brand) == "" && (named || tables.MarkedIn(items[i].Name, food.Brand)) {
				items[i].Brand, items[i].BrandSaid = food.Brand, said
			}
		}
	}
}

func (s FormScope) nameUnknown(tables *portion.Tables, items []mealItemArgs) {
	for i, it := range items {
		if strings.TrimSpace(it.Brand) != "" && strings.TrimSpace(it.BrandSaid) != "" {
			continue
		}
		if mark := s.unknownMark(tables, it.Name); mark != "" {
			items[i].Brand, items[i].BrandSaid = cmp.Or(strings.TrimSpace(it.Brand), mark), mark
		}
	}
}

func (s FormScope) unknownMark(tables *portion.Tables, name string) string {
	return cmp.Or(tables.MarkByName(name, s.Asked), tables.MarkByName(name, s.Said))
}

func (s FormScope) markAsWritten(official, said string) string {
	said = strings.Join(slices.DeleteFunc(strings.Fields(said), func(word string) bool {
		return !strings.ContainsFunc(word, unicode.IsLetter) && !slices.Contains(strings.Fields(official), word)
	}), " ")
	if said == "" {
		return said
	}
	for _, message := range []string{s.Asked, s.Said} {
		if portion.Mentioned(said, message) {
			return said
		}
		if written := portion.WordsOfMark(message, official+" "+said); written != "" {
			return written
		}
	}
	return said
}

func asRead(food models.FoodWords) mealItemArgs {
	out := mealItemArgs{Name: food.Food, Amount: food.Amount, Brand: food.Brand, BrandSaid: writtenMark(food)}
	if food.Drink {
		out.Group = string(portion.Drinks)
	}
	return out
}

func writtenMark(food models.FoodWords) string {
	if strings.TrimSpace(food.Brand) == "" {
		return ""
	}
	said := portion.WordsOfMark(food.Words, food.Brand)
	if said == "" && food.Odd != "" {
		return strings.TrimSpace(strings.Replace(food.Words, food.Amount, "", 1))
	}
	return said
}

func notUnderstood(it mealItemArgs, food models.FoodWords) bool {
	return strings.TrimSpace(it.Amount) != "" && strings.EqualFold(strings.TrimSpace(it.Amount), strings.TrimSpace(food.Words)) &&
		strings.TrimSpace(food.Food) != "" && !portion.Mentioned(it.Name, food.Words)
}

func markWords(official, said string) string {
	official, said = strings.TrimSpace(official), strings.TrimSpace(said)
	if strings.EqualFold(official, said) {
		return said
	}
	return strings.TrimSpace(official + " " + said)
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
		Brand: official, Said: said, Product: strings.Join(append([]string{name}, size...), " "), Message: s.Said, Place: s.Place,
		Counted:   counted.Count > 0 && !counted.Bare && counted.Unweighed() && counted.Unit != portion.UnitPack,
		Unweighed: counted.Unweighed(),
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

func (s FormScope) searchMarked(ctx context.Context, in reviseArgs, rows []models.MealReviseItem, lines []models.MealLine) ([]unfound, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, err
	}
	var queries []brand.Query
	var at []int
	for i, it := range in.Items {
		said := strings.TrimSpace(it.BrandSaid)
		if s.Brands == nil || strings.TrimSpace(it.Brand) == "" || said == "" || it.Remove {
			continue
		}
		amount := rows[i].Amount
		for _, line := range lines {
			if amount == "" && line.Name == rows[i].Name {
				amount = line.Said
			}
		}
		query, sized := s.brandQuery(tables, rows[i].Name, amount, it.Brand, said)
		rows[i].Brand, rows[i].Label.Sized = markWords(it.Brand, said), sized
		queries, at = append(queries, query), append(at, i)
	}
	if len(queries) == 0 {
		return nil, nil
	}
	lookup, cancel := context.WithTimeout(ctx, s.brandTimeout())
	defer cancel()
	var missed []unfound
	for k, found := range s.Desk.lookup(lookup, s.Brands, queries) {
		row := &rows[at[k]]
		if found.OK {
			row.Label, row.Per100 = labelOf(found.Food, row.Label.Sized)
			continue
		}
		missed = append(missed, unfound{name: row.Name, said: queries[k].Said, err: found.Err})
	}
	return missed, nil
}

type productPage struct {
	label  models.ProductLabel
	per100 map[string]float64
}

func (s FormScope) searchDisputed(ctx context.Context, tables *portion.Tables, in reviseArgs, lines []models.MealLine, rows []models.MealReviseItem) map[string]productPage {
	var queries []brand.Query
	var disputed []models.MealLine
	var sizes []bool
	for _, line := range lines {
		mark := line.Brand
		if mark == "" {
			mark = s.unknownMark(tables, line.Name)
		}
		said := portion.WordsOfMark(s.Said, mark)
		at := rowOf(rows, line.Name)
		if s.Brands == nil || said == "" || !in.disputes(rows, line.Name) || at >= 0 && (rows[at].Remove || rows[at].Brand != "") {
			continue
		}
		amount := line.Said
		if at >= 0 && rows[at].Amount != "" {
			amount = rows[at].Amount
		}
		query, sized := s.brandQuery(tables, line.Name, amount, mark, said)
		queries, disputed, sizes = append(queries, query), append(disputed, line), append(sizes, sized)
	}
	pages := map[string]productPage{}
	if len(queries) == 0 {
		return pages
	}
	lookup, cancel := context.WithTimeout(ctx, s.brandTimeout())
	defer cancel()
	for k, found := range s.Desk.lookup(lookup, s.Brands, queries) {
		if !found.OK {
			continue
		}
		label, per100 := labelOf(found.Food, sizes[k])
		if !samePage(label, disputed[k].Label) {
			pages[disputed[k].Name] = productPage{label: label, per100: per100}
		}
	}
	return pages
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
		return fmt.Errorf("%s: %s г Павел сказал про «%s», а не про эту еду; передай amount с его словами о ней, вес оценится сам", name, figure(grams), other)
	}
	return nil
}

func productName(tables *portion.Tables, name string, q brand.Query) string {
	said := strings.TrimSpace(q.Said)
	if tables.MarkedIn(name, said) || tables.MarkedIn(name, q.Brand) {
		return name
	}
	return strings.TrimSpace(said + " " + name)
}
