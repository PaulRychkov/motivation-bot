package portion

import (
	"regexp"
	"slices"
	"strings"
)

const (
	tailDropped  = 0.9
	wordDropped  = 0.8
	rounding     = 1e-9
	exactLeast   = sameStem * (1 - queryShare + queryShare*sameStem)
	foreignGroup = 0.7

	adjectiveLeast = 5
	rootLeast      = 4
	rootSlack      = 2
	prefixLeast    = 3
)

var adjectiveEndings = []string{"ый", "ий", "ой", "ая", "яя", "ые", "ие"}

type wording struct {
	tokens []string
	weight float64
	exact  bool
}

func (w wording) score(raw float64) float64 {
	if w.exact && raw < exactLeast-rounding {
		return 0
	}
	return raw * w.weight
}

func (w wording) sameName(match float64) bool {
	return w.weight == whole && len(w.tokens) > 1 && match >= foodSure
}

func (w wording) text() string { return strings.Join(w.tokens, " ") }

var tailPattern = regexp.MustCompile(`[,;:()+/]|(?:^|\s)(?:с|со|и|или|под|в|во|из|на|без|к|для|наподобие|типа|вроде|with|and|or|in|of|on|from|like|without)(?:\s|$)`)

var materialPattern = regexp.MustCompile(`\sиз\s+(.+)$`)

func (t *Tables) wordings(name, ignored string) []wording {
	forms := t.heads(name, ignored)
	if mentions(name, ignored) {
		forms = slices.DeleteFunc(forms, wording.nameless)
	}
	if len(forms) == 0 {
		return nil
	}
	last := forms[len(forms)-1]
	if full := t.spelled(name, ignored); len(full.tokens) > len(forms[0].tokens) {
		forms = append([]wording{full}, forms...)
	}
	forms = append(forms, last.shorter()...)
	if made := materialPattern.FindStringSubmatch(strings.ToLower(name)); made != nil {
		if of := t.heads(made[1], ignored); len(of) > 0 {
			forms = append(forms, wording{tokens: of[len(of)-1].tokens, weight: last.weight * wordDropped, exact: true})
		}
	}
	return forms
}

func (t *Tables) spelled(name, ignored string) wording {
	skip := words(ignored)
	tokens := slices.DeleteFunc(contentWords(name), func(token string) bool {
		return slices.ContainsFunc(skip, func(w string) bool { return closeness(token, w) > 0 })
	})
	return wording{tokens: tokens, weight: whole, exact: true}
}

func (m ModifierRow) within(name string) bool {
	tokens := contentWords(name)
	return slices.ContainsFunc(m.Phrases, func(phrase []string) bool { return findPhrase(tokens, phrase) != phraseNoMatch })
}

func (t *Tables) heads(name, ignored string) []wording {
	name = strings.ToLower(strings.TrimSpace(name))
	ends := []int{len(name)}
	for _, at := range tailPattern.FindAllStringIndex(name, -1) {
		ends = append(ends, at[0])
	}
	slices.Sort(ends)
	slices.Reverse(ends)
	skip := words(ignored)
	var out []wording
	weight := whole
	for _, end := range ends {
		tokens := t.nameTokens(name[:end], skip)
		if len(tokens) == 0 || len(out) > 0 && len(tokens) == len(out[len(out)-1].tokens) {
			continue
		}
		out = append(out, wording{tokens: tokens, weight: weight, exact: len(out) > 0 && len(tokens) == 1})
		weight *= tailDropped
	}
	return out
}

const sauceWord = "соус"

func (t *Tables) sauceNamed(line Line) bool {
	forms := t.heads(line.Name, line.Brand)
	if len(forms) == 0 {
		return false
	}
	tokens := forms[len(forms)-1].tokens
	first := slices.IndexFunc(tokens, func(token string) bool { return !adjective(token) })
	return first >= 0 && closeness(tokens[first], sauceWord) > 0
}

func (t *Tables) groupOf(line Line) Group {
	if group := t.ParseGroup(line.Group); group == Oils || !t.sauceNamed(line) {
		return group
	}
	return Sauces
}

type compound struct {
	head  string
	parts []string
}

func (t *Tables) compoundOf(english, ignored string) compound {
	forms := t.heads(english, ignored+" "+englishSizes+" "+englishCuts)
	if len(forms) == 0 {
		return compound{}
	}
	tokens := forms[len(forms)-1].tokens
	if len(tokens) < 2 {
		return compound{}
	}
	return compound{head: tokens[len(tokens)-1], parts: tokens[:len(tokens)-1]}
}

func (c compound) partOnly(f Food) bool {
	if c.head == "" || f.English == "" {
		return false
	}
	name := words(f.English)
	has := func(word string) bool {
		return slices.ContainsFunc(name, func(w string) bool { return sameRoot(word, w) })
	}
	return !has(c.head) && slices.ContainsFunc(c.parts, has)
}

func sameRoot(a, b string) bool {
	if closeness(a, b) > 0 {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	shorter := min(len(ra), len(rb))
	common := 0
	for common < shorter && ra[common] == rb[common] {
		common++
	}
	return common == shorter && shorter >= prefixLeast || common >= rootLeast && common >= shorter-rootSlack
}

func (w wording) shorter() []wording {
	weight := w.weight * wordDropped
	switch {
	case len(w.tokens) > 2:
		var out []wording
		for n := len(w.tokens) - 1; n > 1; n-- {
			out = append(out, wording{tokens: w.tokens[:n], weight: weight})
			weight *= tailDropped
		}
		return append(out, nouns(w.tokens[:2], weight)...)
	case len(w.tokens) == 2:
		return nouns(w.tokens, weight)
	}
	return nil
}

func nouns(tokens []string, weight float64) []wording {
	var out []wording
	for i, token := range tokens {
		if !adjective(token) {
			out = append(out, wording{tokens: tokens[i : i+1], weight: weight, exact: true})
		}
	}
	return out
}

func (w wording) nameless() bool {
	return !slices.ContainsFunc(w.tokens, func(token string) bool { return !adjective(token) })
}

func adjective(word string) bool {
	if len([]rune(word)) < adjectiveLeast {
		return false
	}
	return slices.ContainsFunc(adjectiveEndings, func(ending string) bool { return strings.HasSuffix(word, ending) })
}

func (t *Tables) SizeNames(text string) []string {
	var out []string
	for _, found := range t.ReadSizes(words(text)).Found {
		for _, word := range strings.Fields(found) {
			if adjective(word) {
				out = append(out, word)
			}
		}
	}
	return out
}

func (t *Tables) ServingSizes(text string) (all, resizing []string) {
	found := t.ReadSizes(words(text))
	for i, row := range found.Rows {
		if row.Kind != sizeScaleKind || row.Factor <= servingSmallest || row.Factor >= servingLargest {
			continue
		}
		for _, word := range strings.Fields(found.Found[i]) {
			switch {
			case row.Factor == whole:
				all = append(all, word)
			case adjective(word):
				all, resizing = append(all, word), append(resizing, word)
			}
		}
	}
	return all, resizing
}

func mentions(name, ignored string) bool {
	skip := words(ignored)
	return slices.ContainsFunc(words(name), func(token string) bool {
		return slices.ContainsFunc(skip, func(w string) bool { return closeness(token, w) > 0 })
	})
}

func (t *Tables) akin(a, b Group) bool {
	if a == b || a == OtherFood || b == OtherFood || a == ReadyDishes || b == ReadyDishes || baked(a) && baked(b) {
		return true
	}
	return slices.ContainsFunc(t.byGroup[a].Families, func(code string) bool { return slices.Contains(t.byGroup[b].Families, code) })
}

func (t *Tables) belongs(f Food, group Group) bool {
	return slices.ContainsFunc(t.byGroup[group].Families, func(code string) bool { return strings.HasPrefix(f.ID, code) })
}

func (t *Tables) foreign(f Food, group Group) bool {
	if len(t.byGroup[group].Families) == 0 || group == ReadyDishes || strings.Trim(f.ID, "0123456789") != "" {
		return false
	}
	return !t.belongs(f, group)
}

func (t *Tables) dressing(f Food, group Group) bool {
	return slices.ContainsFunc([]Group{Sauces, Oils}, func(row Group) bool { return !carried(row, group) && t.belongs(f, row) })
}

func (t *Tables) nameTokens(text string, skip []string) []string {
	text, _ = t.halved(text)
	_, rest := t.FindModifiers(words(text))
	_, rest = t.FindModifiers(dropStop(t.ReadSizes(rest).Remain))
	return slices.DeleteFunc(rest, func(token string) bool {
		return slices.ContainsFunc(skip, func(w string) bool { return closeness(token, w) > 0 })
	})
}

func carries(group Group) bool { return group == Sauces || group == Oils }

func carried(row, group Group) bool { return row == group || group == OtherFood || !carries(row) }

func bestOf[T any](forms []wording, find func(tokens []string) (T, float64)) (T, float64) {
	var best T
	bestScore := 0.0
	for _, form := range forms {
		found, raw := find(form.tokens)
		if score := form.score(raw); score > bestScore {
			best, bestScore = found, score
		}
	}
	return best, bestScore
}

func (t *Tables) dishOf(forms []wording, group Group, fits func(DishRow) bool) (DishRow, float64) {
	return bestOf(forms, func(tokens []string) (DishRow, float64) { return t.FindDish(tokens, group, fits) })
}

func (t *Tables) compositionOf(forms []wording, group Group) (DishRow, float64) {
	if len(forms) > 0 {
		if dish, score := t.FindDish(forms[0].tokens, group, nil); forms[0].sameName(score) {
			return dish, score
		}
	}
	dish, score := t.dishOf(forms, group, func(row DishRow) bool { return t.akin(row.Group, group) })
	if score > 0 || len(forms) == 0 {
		return dish, score
	}
	if dish, score = t.FindDish(forms[0].tokens, group, nil); score < dishMatchSure {
		return DishRow{}, 0
	}
	return dish, score
}

func (t *Tables) portionOf(forms []wording, group Group) (PortionRow, float64) {
	return bestOf(forms, func(tokens []string) (PortionRow, float64) { return t.FindPortion(tokens, group) })
}

func (t *Tables) unitGramsOf(forms []wording, u Unit) (float64, bool) {
	if len(forms) == 0 {
		return 0, false
	}
	return t.UnitGrams(forms[0].tokens, u)
}

func (t *Tables) pieceOf(forms []wording, u Unit) (PieceRow, float64) {
	return bestOf(forms, func(tokens []string) (PieceRow, float64) { return t.FindPiece(tokens, u) })
}
