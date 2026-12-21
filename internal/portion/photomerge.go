package portion

import (
	"slices"
	"sort"
	"strings"
)

const (
	sameFoodLeast   = 0.8
	viewTop         = 3.0
	viewOblique     = 2.0
	viewSide        = 1.0
	viewOther       = 1.5
	occludedPenalty = 0.5
	confidenceBonus = 0.5
	closeupPenalty  = 1.0
	medianFrom      = 3
	sourceSeveral   = "несколько снимков: "
	sourceSum       = "сумма предметов на снимке"
)

func (t *Tables) Reconcile(v Vision) PhotoResult {
	if !v.IsFood() {
		return PhotoResult{Text: v.Scene.Text}
	}
	env := t.photoEnvOf(v)
	byMeal := map[Index][]PhotoItem{}
	mealOf := map[string]Index{}
	var order []Index
	for _, it := range v.Items {
		if strings.TrimSpace(it.NameRU) == "" {
			continue
		}
		note := v.Note(it.Photo)
		meal := max(note.Meal, 1)
		if _, ok := byMeal[meal]; !ok {
			order = append(order, meal)
		}
		byMeal[meal] = append(byMeal[meal], t.reconcileItem(it, env, note))
		mealOf[it.ID] = meal
	}
	sort.Slice(order, func(a, b int) bool { return order[a] < order[b] })
	out := PhotoResult{Food: true}
	for _, meal := range order {
		merged := t.mergeMeal(byMeal[meal])
		merged.Photos = photosOfMeal(v, meal)
		out.Meals = append(out.Meals, merged)
	}
	t.addHidden(&out, v, order, mealOf)
	out.Notes = photoNotes(out)
	return out
}

func photosOfMeal(v Vision, meal Index) []Index {
	var out []Index
	for _, n := range v.Photos {
		if max(n.Meal, 1) == meal {
			out = append(out, n.Index)
		}
	}
	return out
}

func (t *Tables) mergeMeal(items []PhotoItem) PhotoMeal {
	var before, after []PhotoItem
	for _, it := range items {
		if it.Role == roleAfter {
			after = append(after, it)
			continue
		}
		before = append(before, it)
	}
	if len(after) > 0 && len(before) > 0 {
		return PhotoMeal{Items: t.subtract(t.mergeSame(before), t.mergeSame(after)), Eaten: true}
	}
	return PhotoMeal{Items: t.mergeSame(items)}
}

func (t *Tables) sameFood(a, b PhotoItem) bool {
	if a.Group != b.Group && a.Group != OtherFood && b.Group != OtherFood {
		return false
	}
	if !a.State.Compatible(b.State) {
		return false
	}
	return SameName(a.Name, b.Name)
}

func SameName(a, b string) bool {
	short, long := contentWords(a), contentWords(b)
	if len(short) == 0 || len(long) == 0 {
		return false
	}
	if len(short) > len(long) {
		short, long = long, short
	}
	return coverage(long, short) >= sameFoodLeast
}

func (t *Tables) mergeSame(items []PhotoItem) []PhotoItem {
	var groups [][]PhotoItem
	for _, it := range items {
		placed := false
		for i := range groups {
			if t.sameFood(groups[i][0], it) {
				groups[i] = append(groups[i], it)
				placed = true
				break
			}
		}
		if !placed {
			groups = append(groups, []PhotoItem{it})
		}
	}
	out := make([]PhotoItem, 0, len(groups))
	for _, g := range groups {
		out = append(out, mergeGroup(g))
	}
	return out
}

func mergeGroup(group []PhotoItem) PhotoItem {
	byPhoto := map[Index][]PhotoItem{}
	var order []Index
	for _, it := range group {
		photo := it.Photos[0]
		if _, ok := byPhoto[photo]; !ok {
			order = append(order, photo)
		}
		byPhoto[photo] = append(byPhoto[photo], it)
	}
	candidates := make([]PhotoItem, 0, len(order))
	for _, photo := range order {
		candidates = append(candidates, sumItems(byPhoto[photo]))
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	return combinePhotos(candidates)
}

func sumItems(list []PhotoItem) PhotoItem {
	out := list[0]
	if len(list) == 1 {
		return out
	}
	out.Flags = append([]string(nil), out.Flags...)
	out.Stated, out.Piece = true, true
	out.Likely, out.Low, out.High, out.Count = 0, 0, 0, 0
	out.Direct, out.Volume = Range{}, Range{}
	directAll, volumeAll := true, true
	for _, it := range list {
		out.Likely += it.Likely
		out.Low += it.Low
		out.High += it.High
		out.Count += it.Count
		out.Stated = out.Stated && it.Stated
		out.Piece = out.Piece && it.Piece
		out.Disagree = out.Disagree || it.Disagree
		out.Flags = unionFlags(out.Flags, it.Flags)
		if out.Per100 == nil {
			out.Per100 = it.Per100
		}
		directAll, volumeAll = directAll && it.Direct.Likely > 0, volumeAll && it.Volume.Likely > 0
		out.Direct, out.Volume = out.Direct.Plus(it.Direct), out.Volume.Plus(it.Volume)
	}
	if !directAll {
		out.Direct = Range{}
	}
	if !volumeAll {
		out.Volume = Range{}
	}
	out.Source = sourceSum
	return out
}

func unionFlags(a, b []string) []string {
	for _, f := range b {
		known := false
		for _, g := range a {
			known = known || g == f
		}
		if !known {
			a = append(a, f)
		}
	}
	return a
}

func viewRank(view string) float64 {
	switch {
	case view == "top":
		return viewTop
	case strings.HasPrefix(view, "oblique"):
		return viewOblique
	case view == "side":
		return viewSide
	}
	return viewOther
}

func (p PhotoItem) quality() float64 {
	score := viewRank(p.View) + (1-p.Occluded)*occludedPenalty + p.Confidence*confidenceBonus
	if p.Role == roleCloseup || p.Role == roleLabel {
		score -= closeupPenalty
	}
	return score
}

func combinePhotos(candidates []PhotoItem) PhotoItem {
	known := make([]PhotoItem, 0, len(candidates))
	for _, c := range candidates {
		if c.Likely > 0 {
			known = append(known, c)
		}
	}
	if len(known) == 0 {
		known = candidates
	}
	primary := known[0]
	for _, c := range known[1:] {
		if c.quality() > primary.quality() {
			primary = c
		}
	}
	for _, c := range known {
		if c.Stated {
			primary = c
			break
		}
	}
	if !primary.Stated {
		for _, c := range known {
			if c.Piece {
				primary = c
				break
			}
		}
	}
	out := primary
	out.Photos = nil
	out.Flags = append([]string(nil), primary.Flags...)
	for _, c := range candidates {
		out.Photos = append(out.Photos, c.Photos...)
		out.Flags = unionFlags(out.Flags, c.Flags)
		out.Disagree = out.Disagree || c.Disagree
		if out.Per100 == nil {
			out.Per100 = c.Per100
		}
	}
	if primary.Stated || primary.Piece || primary.Likely <= 0 {
		return out
	}
	likelies := make([]float64, 0, len(known))
	for _, c := range known {
		likelies = append(likelies, c.Likely)
		out.Low, out.High = min(out.Low, c.Low), max(out.High, c.High)
	}
	if len(known) >= medianFrom {
		out.Likely = median(likelies)
	}
	out.Low, out.High = min(out.Low, out.Likely), max(out.High, out.Likely)
	out.Source = sourceSeveral + primary.Source
	return out
}

func median(values []float64) float64 {
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

func (t *Tables) subtract(before, after []PhotoItem) []PhotoItem {
	out := make([]PhotoItem, 0, len(before))
	for _, b := range before {
		var left *PhotoItem
		for i := range after {
			if t.sameFood(b, after[i]) {
				left = &after[i]
				break
			}
		}
		if left == nil || b.Likely <= 0 || left.Likely <= 0 {
			out = append(out, b)
			continue
		}
		likely := b.Likely - left.Likely
		if likely <= 0 {
			continue
		}
		eaten := b
		eaten.Likely = likely
		eaten.Low = min(max(0, b.Low-left.High), likely)
		eaten.High = max(b.High-left.Low, likely)
		eaten.Stated, eaten.Piece = false, false
		eaten.Direct, eaten.Volume = Range{}, Range{}
		eaten.Source = sourceDiff
		out = append(out, eaten)
	}
	return out
}

func (t *Tables) addHidden(out *PhotoResult, v Vision, order []Index, mealOf map[string]Index) {
	if len(out.Meals) == 0 {
		return
	}
	for _, h := range v.Hidden {
		what := strings.TrimSpace(h.What)
		if float64(h.Presence) < presenceLeast || h.Grams.Likely <= 0 || what == "" {
			continue
		}
		meal := 0
		if m, ok := mealOf[h.For]; ok {
			for i, id := range order {
				if id == m {
					meal = i
				}
			}
		}
		if isOilLine(h) {
			if readyDish(out.Meals[meal], h.For) {
				continue
			}
			if flag := oilFlagFor(v, h.For); flag != "" && addFlag(&out.Meals[meal], h.For, flag) {
				continue
			}
		}
		low, high := h.Grams.Low, h.Grams.High
		if low <= 0 {
			low = h.Grams.Likely / 2
		}
		if high <= 0 {
			high = h.Grams.Likely * 2
		}
		out.Meals[meal].Items = append(out.Meals[meal].Items, PhotoItem{
			Name: what, English: h.NameEN, Group: hiddenGroup(t, h), Likely: h.Grams.Likely, Low: low, High: high, Source: sourceHidden, Added: true,
		})
	}
}

func readyDish(m PhotoMeal, id string) bool {
	return slices.ContainsFunc(m.Items, func(it PhotoItem) bool { return it.ID == id && it.Group == ReadyDishes })
}

func isOilLine(h HiddenLine) bool {
	text := strings.ToLower(h.Topic + " " + h.What + " " + h.NameEN)
	return containsAny(text, "oil", "масл", "fat", "жир")
}

func oilFlagFor(v Vision, id string) string {
	for _, it := range v.Items {
		if it.ID != id {
			continue
		}
		if ParseState(it.State) == StateDeepFried {
			return "во фритюре"
		}
		return "на масле"
	}
	return ""
}

func addFlag(m *PhotoMeal, id, flag string) bool {
	for i := range m.Items {
		if m.Items[i].ID != id {
			continue
		}
		m.Items[i].Flags = unionFlags(m.Items[i].Flags, []string{flag})
		return true
	}
	return false
}

func hiddenGroup(t *Tables, h HiddenLine) Group {
	if g := t.ParseGroup(h.Group); g != OtherFood {
		return g
	}
	text := strings.ToLower(h.Topic + " " + h.What + " " + h.NameEN)
	switch {
	case isOilLine(h):
		return Oils
	case containsAny(text, "sugar", "сахар", "мед", "honey"):
		return Sweets
	case containsAny(text, "sauce", "соус", "майонез", "кетчуп", "dressing"):
		return Sauces
	}
	return OtherFood
}

func photoNotes(r PhotoResult) []string {
	var notes []string
	for _, m := range r.Meals {
		for _, it := range m.Items {
			switch {
			case it.Disagree:
				notes = append(notes, "«"+it.Name+"»: оценка модели и расчёт по объёму расходятся больше чем вдвое, диапазон расширен")
			case it.Source == sourceUsual:
				notes = append(notes, "«"+it.Name+"»: размера по снимку нет, будет обычная порция")
			}
		}
	}
	return notes
}
