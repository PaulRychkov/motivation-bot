package brand

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	kcalAgreement      = 0.08
	kcalAgreementFloor = 2
	grossRatio         = 1.5
	grossKcal          = 10
	titleRunesAtMost   = 100
)

type group []candidate

func kcalAgree(a, b float64) bool {
	return math.Abs(a-b) <= max(kcalAgreement*max(a, b), kcalAgreementFloor)
}

func (g group) agree() bool {
	for i := range g {
		for j := i + 1; j < len(g); j++ {
			if !kcalAgree(g[i].Per100.Kcal, g[j].Per100.Kcal) {
				return false
			}
		}
	}
	return true
}

func (g group) confirmed() group {
	var out group
	for _, c := range g {
		if c.Confirmed {
			out = append(out, c)
		}
	}
	return out
}

func (g group) sites() int {
	seen := map[string]bool{}
	for _, c := range g {
		seen[c.Site] = true
	}
	return len(seen)
}

func (g group) trusted() bool {
	return len(g.confirmed()) > 0 || g.sites() >= 2
}

func grossly(a, b float64) bool {
	return math.Abs(a-b) > grossKcal && max(a, b) > grossRatio*min(a, b)
}

func (g group) fetched() group {
	var out group
	for _, c := range g {
		if c.Fetched {
			out = append(out, c)
		}
	}
	return out
}

func (c candidate) official() bool { return c.Confirmed && c.Maker && c.Local }

func (g group) official() bool { return slices.ContainsFunc(g, candidate.official) }

func outranks(a, b group) bool {
	if a.official() != b.official() {
		return a.official()
	}
	if (len(a.confirmed()) > 0) != (len(b.confirmed()) > 0) {
		return len(a.confirmed()) > 0
	}
	if a.sites() != b.sites() {
		return a.sites() > b.sites()
	}
	return len(a) > len(b)
}

func bestGroup(pool []candidate, accepted func(group) bool) (group, bool) {
	var best group
	for mask := 1; mask < 1<<len(pool); mask++ {
		var g group
		for i, c := range pool {
			if mask&(1<<i) != 0 {
				g = append(g, c)
			}
		}
		if !g.agree() || !accepted(g) {
			continue
		}
		if best == nil || outranks(g, best) {
			best = g
		}
	}
	return best, best != nil
}

func seconded(g group) bool { return g.sites() >= 2 && len(g.fetched()) > 0 }

func crossChecked(g group, pool []candidate) (group, bool) {
	if g.sites() >= 2 || g.official() {
		return g, true
	}
	claimed := medianNutrition(g).Kcal
	if confirmed := g.confirmed(); len(confirmed) > 0 {
		claimed = confirmed[0].Per100.Kcal
	}
	var against []candidate
	for _, c := range pool {
		if c.Site == g[0].Site {
			continue
		}
		if kcalAgree(c.Per100.Kcal, claimed) {
			return g, true
		}
		if grossly(c.Per100.Kcal, claimed) {
			against = append(against, c)
		}
	}
	if len(against) == 0 {
		return g, true
	}
	return bestGroup(against, seconded)
}

func settle(key string, q Query, candidates []candidate, at time.Time) (food models.BrandFood, found, contested bool) {
	var exact, variants []candidate
	for _, c := range candidates {
		if c.Variant {
			variants = append(variants, c)
		} else {
			exact = append(exact, c)
		}
	}
	missing := models.BrandFood{Key: key, Brand: q.Brand, Product: q.Product, Title: productName(q), Missing: true, FoundAt: at}
	for _, pool := range []group{exact, variants} {
		g, ok := bestGroup(pool.fetched(), group.trusted)
		if !ok {
			continue
		}
		if g, ok = crossChecked(g, pool); !ok {
			return missing, false, true
		}
		return foodOf(key, q, g, at), true, false
	}
	return missing, false, false
}

func productName(q Query) string {
	product := strings.TrimSpace(q.Product)
	if said := strings.TrimSpace(q.Said); said != "" && !strings.Contains(strings.ToLower(product), strings.ToLower(said)) {
		return strings.TrimSpace(product + " " + said)
	}
	return product
}

func foodOf(key string, q Query, g group, at time.Time) models.BrandFood {
	source, values := g.source(), medianNutrition(g)
	if source.Confirmed {
		values = source.Per100
	}
	return models.BrandFood{
		Key:        key,
		Brand:      q.Brand,
		Product:    q.Product,
		Title:      titleOf(q, source),
		Kcal:       values.Kcal,
		Protein:    values.Protein,
		Fat:        values.Fat,
		Carbs:      values.Carbs,
		Fiber:      values.Fiber,
		PackGrams:  g.printed(func(c candidate) float64 { return c.PackGrams }),
		PieceGrams: g.printed(func(c candidate) float64 { return c.PieceGrams }),
		Pieces:     int(math.Round(g.printed(func(c candidate) float64 { return c.Pieces }))),
		Source:     source.URL,
		Sources:    sourcesOf(g),
		FoundAt:    at,
	}
}

func titleOf(q Query, source candidate) string {
	name := productName(q)
	label := clipped(source.Title)
	if !source.Variant {
		if label == "" {
			return name
		}
		return label
	}
	if label == "" {
		label = source.Site
	}
	return fmt.Sprintf("%s (близкий вариант той же линейки: %s)", name, label)
}

func clipped(title string) string {
	if utf8.RuneCountInString(title) <= titleRunesAtMost {
		return title
	}
	return string([]rune(title)[:titleRunesAtMost])
}

func (g group) source() candidate { return g.ordered()[0] }

func (g group) ordered() group {
	standing := func(c candidate) int {
		switch {
		case c.official():
			return 0
		case c.Confirmed:
			return 1
		case c.Named:
			return 2
		}
		return 3
	}
	out := slices.Clone(g)
	slices.SortStableFunc(out, func(a, b candidate) int { return standing(a) - standing(b) })
	return out
}

func sourcesOf(g group) []string {
	ordered := g.ordered()
	var urls []string
	for _, c := range ordered {
		if !slices.Contains(urls, c.URL) {
			urls = append(urls, c.URL)
		}
	}
	return urls
}

func medianNutrition(g group) nutrition {
	pick := func(field func(nutrition) float64) float64 {
		values := make([]float64, 0, len(g))
		for _, c := range g {
			values = append(values, field(c.Per100))
		}
		return median(values)
	}
	return nutrition{
		Kcal:    pick(func(n nutrition) float64 { return n.Kcal }),
		Protein: pick(func(n nutrition) float64 { return n.Protein }),
		Fat:     pick(func(n nutrition) float64 { return n.Fat }),
		Carbs:   pick(func(n nutrition) float64 { return n.Carbs }),
		Fiber:   pick(func(n nutrition) float64 { return n.Fiber }),
	}
}

func (g group) printed(field func(candidate) float64) float64 {
	if source := g.source(); source.official() && field(source) > 0 {
		return field(source)
	}
	var values []float64
	for _, c := range g {
		if v := field(c); v > 0 {
			values = append(values, v)
		}
	}
	return median(values)
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return rounded((sorted[middle-1] + sorted[middle]) / 2)
}
