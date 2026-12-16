package tools

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

type Brands interface {
	FindAll(ctx context.Context, queries []brand.Query) []brand.Found
}

const (
	oneOfIt      = 1
	unclearWords = "unclear words"
	unclearRule  = "ещё не записано: в базе блюд нет слов у строк: %s. Если это марка, сеть или название с упаковки — добавь этой строке brand и brand_said; если в слове опечатка — исправь name; если это обычная еда — оставь как есть. Остальные строки не меняй и вызови log_meal ещё раз со всеми строками"
)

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

func (s FormScope) revisionSaid(in reviseArgs) error {
	if strings.TrimSpace(s.Said) == "" {
		return nil
	}
	tables, err := portion.DefaultTables()
	if err != nil {
		return err
	}
	figures := []float64{in.TotalKcal}
	for _, it := range in.Items {
		figures = append(figures, it.Grams)
	}
	said := tables.Numbers(s.Said)
	for _, v := range figures {
		if v > 0 && !slices.Contains(said, v) {
			return fmt.Errorf("в словах Павла нет числа %s: grams и total_kcal — только числа, которые он назвал; без них передай verdict", strconv.FormatFloat(v, 'f', -1, 64))
		}
	}
	return nil
}

func (s FormScope) eaten(ctx context.Context, items []mealItemArgs) ([]models.MealItem, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, err
	}
	out := make([]models.MealItem, 0, len(items))
	var queries []brand.Query
	var branded []int
	var unclear []string
	for i, it := range items {
		if figure := s.unsaid(tables, it.Amount); figure != "" {
			return nil, fmt.Errorf("%s: в словах Павла нет числа %s; в amount идут только его слова о количестве, дословно", it.Name, figure)
		}
		if unknown := tables.Unknown(it.Name); strings.TrimSpace(it.Brand) == "" && len(unknown) > 0 {
			unclear = append(unclear, fmt.Sprintf("«%s» (%s)", it.Name, strings.Join(unknown, ", ")))
		}
		out = append(out, models.MealItem{
			Name: strings.TrimSpace(it.Name), English: it.English, Brand: strings.TrimSpace(it.Brand + " " + it.BrandSaid), Amount: it.Amount, Addition: it.Addition, Group: it.Group, State: it.State, Flags: it.Flags,
		})
		if s.Brands != nil && strings.TrimSpace(it.Brand) != "" && strings.TrimSpace(it.BrandSaid) != "" {
			size := tables.SizeNames(it.Amount)
			queries = append(queries, brand.Query{Brand: it.Brand, Said: it.BrandSaid, Product: strings.Join(append([]string{it.Name}, size...), " "), Message: s.Said})
			branded = append(branded, i)
			out[i].Label.Sized = len(size) > 0 || len(tables.SizeNames(it.Name)) > 0
		}
	}
	if s.Brands != nil && len(unclear) > 0 && s.Desk.first(unclearWords) {
		return nil, fmt.Errorf(unclearRule, strings.Join(unclear, "; "))
	}
	if len(queries) == 0 {
		return out, nil
	}
	for k, found := range s.Brands.FindAll(ctx, queries) {
		it := &out[branded[k]]
		if !found.OK {
			continue
		}
		it.Name = productName(it.Name, queries[k])
		it.Per100 = map[string]float64{
			portion.Kcal: found.Food.Kcal, portion.Protein: found.Food.Protein, portion.Fat: found.Food.Fat, portion.Carbs: found.Food.Carbs,
		}
		if found.Food.Fiber > 0 {
			it.Per100[portion.Fiber] = found.Food.Fiber
		}
		it.Label = models.ProductLabel{
			Title: found.Food.Title, Pack: math.Max(0, found.Food.PackGrams), Piece: math.Max(0, found.Food.PieceGrams),
			Pieces: math.Max(0, float64(found.Food.Pieces)), Source: found.Food.Source, Sized: it.Label.Sized,
		}
	}
	return out, nil
}

func productName(name string, q brand.Query) string {
	if strings.Contains(strings.ToLower(name), strings.ToLower(q.Brand)) {
		return name
	}
	return strings.TrimSpace(name + " " + q.Brand)
}
