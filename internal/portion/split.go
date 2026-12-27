package portion

import (
	"regexp"
	"slices"
	"strings"
)

var (
	withPattern     = regexp.MustCompile(`(?i)^(.+?)\s+(?:со?|with)\s+(.+)$`)
	togetherPattern = regexp.MustCompile(`(?i)\s*(?:,|\+|\s(?:и|and)\s)\s*`)
	garnishGroups   = []Group{WholeGrains, RefinedGrains, VegetablesOther, Legumes}
	meatGroups      = []Group{Poultry, RedMeat, ProcessedMeat, Fish}
)

func (l Line) plain() bool {
	return l.Appraisal == nil && l.Grams == 0 && l.Count == 0 && l.Guess == 0 && l.Brand == "" && l.Query == "" && !l.Per100.Known() && !l.Label.Known()
}

func (a Amount) usual() bool {
	return !a.Stated() && a.Count <= whole && a.Kcal == 0 && a.Kcal100 == 0 && !a.OfPack && !a.Bare && len(a.Like) == 0
}

func (t *Tables) servedRow(name string) (PortionRow, float64) {
	forms := t.wordings(name, "")
	row, score := t.portionOf(forms, OtherFood)
	if carries(row.Group) {
		row, score = t.portionOf(forms, ReadyDishes)
	}
	served := func(d DishRow) bool { return d.Served() && !carries(d.Group) }
	if dish, fit := t.dishOf(forms, OtherFood, served); fit > score {
		return dish.portion(), fit
	}
	return row, score
}

func plate(d DishRow) bool { return !carries(d.Group) }

func (r PortionRow) nominative(word string) string {
	for _, phrase := range r.phrases {
		for _, w := range phrase {
			if closeness(word, w) > 0 {
				return w
			}
		}
	}
	return word
}

func (r PortionRow) titled(part string) string {
	first, rest, _ := strings.Cut(strings.TrimSpace(part), " ")
	return strings.TrimSpace(r.nominative(strings.ToLower(first)) + " " + rest)
}

func (t *Tables) Split(line Line) []Line {
	whole := []Line{line}
	found := withPattern.FindStringSubmatch(strings.TrimSpace(line.Name))
	if found == nil || !line.plain() || !t.ParseAmount(line.Amount).usual() || len(t.contents(line)) >= partsLeast {
		return whole
	}
	if forms := t.wordings(line.Name, ""); len(forms) > 0 {
		if _, score := t.FindDish(forms[0].tokens, OtherFood, plate); score >= dishMatchSure {
			return whole
		}
	}
	garnish, score := t.servedRow(found[1])
	if score < dishMatchSure || !slices.Contains(garnishGroups, garnish.Group) {
		return whole
	}
	var meats []Line
	var others []string
	for _, part := range togetherPattern.Split(found[2], -1) {
		row, fit := t.servedRow(part)
		if fit < dishMatchLeast || !slices.Contains(meatGroups, row.Group) {
			others = append(others, part)
			continue
		}
		meat := line
		meat.Name, meat.English, meat.Group = row.titled(part), "", string(row.Group)
		meats = append(meats, meat)
	}
	if len(meats) == 0 {
		return whole
	}
	base := line
	base.Name, base.Group = found[1], string(garnish.Group)
	if len(others) > 0 {
		base.Name += " с " + strings.Join(others, " и ")
	}
	if in := withPattern.FindStringSubmatch(strings.TrimSpace(line.English)); in != nil {
		base.English = in[1]
		if len(meats) == 1 && len(others) == 0 {
			meats[0].English = in[2]
		}
	}
	return append([]Line{base}, meats...)
}

func (t *Tables) SplitAll(lines []Line) []Line {
	out := make([]Line, 0, len(lines))
	for _, line := range lines {
		if line.Appraisal.usable() {
			out = append(out, line)
			continue
		}
		out = append(out, t.Split(line)...)
	}
	return out
}
