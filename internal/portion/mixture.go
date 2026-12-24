package portion

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"sync"
)

const (
	partsLeast       = 2
	partFound        = 0.85
	partFormsTried   = 3
	partEnergy       = 150.0
	dressingShare    = 0.5
	mixtureNamed     = 0.5
	averageSauceName = "соус в среднем"
	originByContents = "состав по названным продуктам: "
)

var mixtureWords = strings.Fields("салат салатик микс ассорти рагу боул нарезка смесь")

type ingredient struct {
	name     string
	per100   Nutrients
	dressing bool
}

func (i ingredient) share() float64 {
	share := min(whole, partEnergy/max(i.per100[Kcal], 1))
	if i.dressing {
		share = min(share, dressingShare)
	}
	return share
}

func (t *Tables) contents(line Line) [][]string {
	if line.Per100.Known() || line.Label.Known() || strings.TrimSpace(line.Query) != "" {
		return nil
	}
	name, brand := line.known()
	skip := words(brand)
	var out [][]string
	for i, segment := range tailPattern.Split(strings.ToLower(name), -1) {
		tokens := t.nameTokens(segment, skip)
		if i == 0 {
			head := slices.IndexFunc(tokens, func(token string) bool { return !adjective(token) })
			if head < 0 || !slices.ContainsFunc(mixtureWords, func(w string) bool { return closeness(tokens[head], w) > 0 }) {
				return nil
			}
			for _, token := range tokens[head+1:] {
				if !adjective(token) {
					out = append(out, []string{token})
				}
			}
			continue
		}
		if len(tokens) > 0 {
			out = append(out, tokens)
		}
	}
	return out
}

func (e *Estimator) mixture(ctx context.Context, line Line) (Food, bool) {
	named := e.Tables.contents(line)
	if len(named) < partsLeast {
		return Food{}, false
	}
	found := make([][]ingredient, len(named))
	var wg sync.WaitGroup
	for i, tokens := range named {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i] = e.ingredientsOf(ctx, tokens)
		}()
	}
	wg.Wait()
	var parts []ingredient
	missed := 0
	for _, some := range found {
		if len(some) == 0 {
			missed++
		}
		parts = append(parts, some...)
	}
	if len(parts) < partsLeast || float64(missed) > mixtureNamed*float64(len(named)) {
		return Food{}, false
	}
	names := make([]string, len(parts))
	for i, p := range parts {
		names[i] = p.name
	}
	return Food{Name: strings.Join(names, ", "), Per100: mixed(parts), Match: foodSure, Contents: names}, true
}

func (e *Estimator) ingredientsOf(ctx context.Context, tokens []string) []ingredient {
	if one, ok := e.ingredient(ctx, tokens); ok {
		return []ingredient{one}
	}
	var out []ingredient
	if len(tokens) > 1 {
		for _, token := range tokens {
			if one, ok := e.ingredient(ctx, []string{token}); ok {
				out = append(out, one)
			}
		}
	}
	if len(out) == 0 {
		return e.averageSauce(tokens)
	}
	return out
}

func (e *Estimator) averageSauce(tokens []string) []ingredient {
	if !slices.ContainsFunc(tokens, func(token string) bool { return closeness(token, sauceWord) > 0 }) {
		return nil
	}
	usual, ok := e.Tables.Profile(Sauces)
	if !ok {
		return nil
	}
	return []ingredient{{name: averageSauceName, per100: usual, dressing: true}}
}

func (e *Estimator) ingredient(ctx context.Context, tokens []string) (ingredient, bool) {
	queries := e.Tables.inflections(tokens)
	for _, query := range queries {
		if row, score := e.Tables.FindDish(words(query), OtherFood, nil); score >= dishMatchSure && row.Per100.Known() {
			return ingredient{name: row.NameRU, per100: row.Per100, dressing: carries(row.Group)}, true
		}
	}
	if e.Foods == nil {
		return ingredient{}, false
	}
	for _, query := range queries {
		foods, err := e.Foods.Search(ctx, query, foodsCompared)
		if err != nil {
			return ingredient{}, false
		}
		for _, f := range foods {
			dressing := e.Tables.belongs(f, Sauces) || e.Tables.belongs(f, Oils)
			named := coverage(contentWords(f.Name), contentWords(query)) >= sameStem
			if f.Per100.Known() && (named && f.Match >= partFound || !dressing && f.Match >= foodSure) {
				return ingredient{name: f.Name, per100: f.Per100, dressing: dressing}, true
			}
		}
	}
	return ingredient{}, false
}

func (t *Tables) inflections(tokens []string) []string {
	out := []string{strings.Join(tokens, " ")}
	if len(tokens) != 1 {
		return out
	}
	known := slices.Clone(t.vocabulary[stemKey(tokens[0])])
	slices.SortStableFunc(known, func(a, b string) int { return cmp.Compare(len(a), len(b)) })
	for _, word := range known {
		if len(out) == partFormsTried {
			break
		}
		if inflected(tokens[0], word) && !slices.Contains(out, word) {
			out = append(out, word)
		}
	}
	return out
}

func mixed(parts []ingredient) Nutrients {
	total := 0.0
	out := Nutrients{}
	for _, p := range parts {
		share := p.share()
		total += share
		for key, v := range p.per100 {
			out[key] += v * share
		}
	}
	for key, v := range out {
		out[key] = math.Round(v/total*roundTo) / roundTo
	}
	return out
}
