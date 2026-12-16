package portion

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	foodsCompared    = 5
	foodLikely       = 0.45
	foodSure         = 0.95
	sameEnergyShare  = 0.25
	bandLeeway       = 0.15
	searchParallel   = 16
	defaultSugarPart = 0.5
	nameWordsLeast   = 3
	guessFloor       = 0.5
	waterKey         = "water"
	photoSigmaLeast  = 0.08
	photoSigmaMost   = 0.7
)

type FoodPortion struct {
	Name  string  `json:"name"`
	Grams float64 `json:"grams"`
}

type Food struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	English  string        `json:"english,omitempty"`
	Per100   Nutrients     `json:"per_100"`
	Portions []FoodPortion `json:"portions,omitempty"`
	Match    float64       `json:"match"`
}

type Catalogue interface {
	Search(ctx context.Context, query string, limit int) ([]Food, error)
}

type LastPortion struct {
	Grams  float64
	Per100 Nutrients
}

type History interface {
	Last(dish string, same bool) (LastPortion, bool)
}

type Line struct {
	Name       string     `json:"name"`
	Amount     string     `json:"amount,omitempty"`
	Grams      float64    `json:"grams,omitempty"`
	Count      float64    `json:"count,omitempty"`
	Group      string     `json:"group,omitempty"`
	State      string     `json:"state,omitempty"`
	Flags      []string   `json:"flags,omitempty"`
	Per100     Nutrients  `json:"per_100,omitempty"`
	Guess      float64    `json:"guess,omitempty"`
	GuessLow   float64    `json:"guess_low,omitempty"`
	GuessHigh  float64    `json:"guess_high,omitempty"`
	Query      string     `json:"query,omitempty"`
	Processing Processing `json:"processing,omitempty"`
}

type Estimator struct {
	Tables        *Tables
	Foods         Catalogue
	History       History
	Factors       FactorSet
	SearchTimeout time.Duration
}

type Result struct {
	Items        []Item
	SearchErrors []error
}

func (e *Estimator) Estimate(ctx context.Context, lines []Line) Result {
	found := make([][]Food, len(lines))
	errs := make([]error, len(lines))
	if e.Foods != nil {
		searching := ctx
		if e.SearchTimeout > 0 {
			var cancel context.CancelFunc
			searching, cancel = context.WithTimeout(ctx, e.SearchTimeout)
			defer cancel()
		}
		var wg sync.WaitGroup
		slots := make(chan struct{}, searchParallel)
		for i, line := range lines {
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				query := strings.TrimSpace(line.Query)
				if query == "" {
					query = line.Name
				}
				found[i], errs[i] = e.Foods.Search(searching, query, foodsCompared)
			}()
		}
		wg.Wait()
	}
	var out Result
	for i, line := range lines {
		if errs[i] != nil {
			out.SearchErrors = append(out.SearchErrors, fmt.Errorf("%s: %w", line.Name, errs[i]))
		}
		out.Items = append(out.Items, e.One(line, found[i]))
	}
	return out
}

func (e *Estimator) One(line Line, found []Food) Item {
	item := e.build(line, found, e.History)
	item.FirstEvidence = item.Evidence
	switch {
	case item.Evidence == EvidenceLast:
		item.BaseKcal = e.build(line, found, nil).Kcal()
	case item.Evidence.Stated():
		item.BaseKcal = item.Kcal()
	default:
		item.BaseKcal = item.Kcal()
		if f := e.Factors.For(item.Dish, item.Group); f != 1 {
			item.Factor = f
			item.Shift(f)
		}
	}
	return item
}

func (e *Estimator) build(line Line, found []Food, history History) Item {
	t := e.Tables
	nameTokens := words(line.Name)
	nameMods, nameRest := t.FindModifiers(nameTokens)
	nameSizing := t.ReadSizes(nameRest)
	amount := t.ParseAmount(line.Amount)
	flagTokens := words(strings.Join(line.Flags, " "))
	mods, rest := t.FindModifiers(append(append(append([]string{}, nameSizing.Remain...), words(line.Amount)...), flagTokens...))
	mods = append(nameMods, mods...)
	query := dropStop(nameSizing.Remain)
	_, query = t.FindModifiers(query)
	if len(query) == 0 {
		query = dropStop(rest)
	}
	scale := amount.Sizing.Scale * nameSizing.Scale
	same := amount.Sizing.Same || nameSizing.Same
	dish := DishKey(t, line.Name)
	group := t.ParseGroup(line.Group)
	state := ParseState(line.State)
	portion, hasPortion := t.FindPortion(query, group)
	if group == OtherFood && hasPortion {
		group = portion.Group
	}
	info, _ := t.Group(group)
	item := Item{
		Name: strings.TrimSpace(line.Name), Dish: dish, Group: group, State: state, Processing: line.Processing,
		Flags: line.Flags, Factor: 1,
	}
	e.per100(&item, line, found, mods, info)
	last := e.grams(&item, line, amount, query, scale, same, dish, portion, hasPortion, found, history)
	if last.Known() && last[Kcal] >= info.KcalPerGram[0]*100 && last[Kcal] <= info.KcalPerGram[1]*100 {
		item.Per100, item.Per100Sigma = last.Clone(), sigmaLast
		item.Per100Lo = max(info.KcalPerGram[0]*100, last[Kcal]*math.Exp(-intervalZ*sigmaLast))
		item.Per100Hi = min(info.KcalPerGram[1]*100, last[Kcal]*math.Exp(intervalZ*sigmaLast))
	}
	return item
}

func (e *Estimator) grams(item *Item, line Line, amount Amount, query []string, scale float64, same bool, dish string, portion PortionRow, hasPortion bool, found []Food, history History) Nutrients {
	t := e.Tables
	set := func(ev Evidence, mid, sigma float64, basis string) {
		item.Evidence, item.Grams, item.Basis = ev, NewInterval(mid, sigma), basis
	}
	count := amount.Count
	if count == 0 && line.Count > 0 {
		count = line.Count
	}
	switch {
	case line.Grams > 0:
		set(EvidenceStated, line.Grams, sigmaStated, fmt.Sprintf("%s г", number(line.Grams)))
		return nil
	case amount.Grams > 0:
		set(EvidenceStated, amount.Grams, sigmaStated, fmt.Sprintf("%s г", number(amount.Grams)))
		return nil
	case amount.ML > 0:
		d := t.Density([]string{item.Name}, item.Group, item.State, KindLiquid)
		sigma := sigmaStated
		if d.Origin != originTable {
			sigma = math.Hypot(sigmaStated, d.LogSigma)
		}
		set(EvidenceStated, amount.ML*d.GramsPerML, sigma, fmt.Sprintf("%s мл", number(amount.ML)))
		return nil
	}
	if count > 0 {
		if each, how, ok := e.pieceGrams(item, query, amount.Unit, found); ok {
			set(EvidenceCount, count*each*scale, sigmaCount, countBasis(count, each*scale, amount.Sizing.Found, how))
			return nil
		}
	}
	if line.Guess > 0 && (line.GuessLow > 0 || line.GuessHigh > 0) {
		item.Evidence, item.Grams = EvidencePhoto, photoInterval(line.Guess, line.GuessLow, line.GuessHigh)
		item.Basis = fmt.Sprintf("по фото, %s г (%s–%s)", number(item.Grams.Mid), number(item.Grams.Low), number(item.Grams.High))
		return nil
	}
	mult := scale
	if count > 1 {
		mult *= count
	}
	if last, ok := lastOf(history, dish, same); ok {
		set(EvidenceLast, last.Grams*mult, sigmaLast, fmt.Sprintf("как в прошлый раз, %s г", number(last.Grams*mult)))
		item.Scale = mult
		return last.Per100
	}
	if hasPortion {
		item.Scale = mult
		item.Evidence, item.Basis = EvidenceUsual, usualBasis(portion.Mid*mult, amount.Sizing.Found)
		item.Grams = Interval{Low: portion.Low * mult, Mid: portion.Mid * mult, High: portion.High * mult, Sigma: portion.Sigma()}
		return nil
	}
	group, hasGroup := t.GroupPortion(item.Group)
	if line.Guess > 0 {
		mid := line.Guess
		if hasGroup {
			mid = min(group.High*max(1, count), max(group.Low*guessFloor, mid))
		}
		set(EvidenceGuess, mid, sigmaGuess, "оценка по описанию")
		return nil
	}
	if hasGroup {
		item.Scale = mult
		item.Evidence, item.Basis = EvidenceUsual, usualBasis(group.Mid*mult, amount.Sizing.Found)
		item.Grams = Interval{Low: group.Low * mult, Mid: group.Mid * mult, High: group.High * mult, Sigma: max(group.Sigma(), sigmaGroup)}
		return nil
	}
	set(EvidenceGuess, max(1, line.Guess), sigmaGuess, "оценка по описанию")
	return nil
}

func photoInterval(likely, low, high float64) Interval {
	switch {
	case low <= 0:
		low = likely * likely / max(high, likely)
	case high <= 0:
		high = likely * likely / min(low, likely)
	}
	low, high = min(low, likely), max(high, likely)
	sigma := max(photoSigmaLeast, min(math.Log(high/low)/(2*intervalZ), photoSigmaMost))
	return Interval{Low: low, Mid: likely, High: high, Sigma: sigma}
}

func lastOf(history History, dish string, same bool) (LastPortion, bool) {
	if history == nil || dish == "" {
		return LastPortion{}, false
	}
	last, ok := history.Last(dish, same)
	return last, ok && last.Grams > 0
}

func usualBasis(grams float64, sizes []string) string {
	out := fmt.Sprintf("обычная порция, %s г", number(grams))
	if len(sizes) > 0 {
		out += " (" + strings.Join(sizes, ", ") + ")"
	}
	return out
}

func countBasis(count, each float64, sizes []string, how string) string {
	out := fmt.Sprintf("%s шт по %s г", number(count), number(each))
	if how != "" {
		out += ", " + how
	}
	if len(sizes) > 0 {
		out += " (" + strings.Join(sizes, ", ") + ")"
	}
	return out
}

func number(v float64) string {
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f", v)
	}
	if v < 10 {
		return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
	}
	return fmt.Sprintf("%.0f", v)
}

func (e *Estimator) pieceGrams(item *Item, query []string, unit Unit, found []Food) (float64, string, bool) {
	t := e.Tables
	if row, ok := t.FindPiece(query, unit); ok {
		how := ""
		if row.Edible {
			how = "съедобная часть"
		}
		return row.Grams, how, true
	}
	if unit.Volumetric() {
		ml, ok := t.MeasureML(unit)
		if !ok {
			return 0, "", false
		}
		kind := KindBulk
		if item.Group == Drinks || item.Group == Sauces || item.Group == Oils {
			kind = KindLiquid
		}
		d := t.Density([]string{item.Name}, item.Group, item.State, kind)
		return ml * d.GramsPerML, "", d.GramsPerML > 0
	}
	if grams, ok := t.UnitGrams(query, unit); ok {
		return grams, "", true
	}
	for _, f := range found {
		if f.Match < foodLikely {
			continue
		}
		if grams, ok := foodPieceGrams(f, unit); ok {
			return grams, "по таблице продуктов", true
		}
	}
	return 0, "", false
}

var volumetricLabels = []string{"cup", "tablespoon", "teaspoon", "fl oz", "cubic", "guideline", "oz", "pint", "quart", "liter", "ml"}

func foodPieceGrams(f Food, unit Unit) (float64, bool) {
	var fallback float64
	for _, p := range f.Portions {
		label := strings.ToLower(p.Name)
		if containsAny(label, volumetricLabels...) || p.Grams <= 0 {
			continue
		}
		switch {
		case unit == UnitSlice && strings.Contains(label, "slice"):
			return p.Grams, true
		case unit == UnitPiece && strings.Contains(label, "medium"):
			return p.Grams, true
		case unit == UnitPiece && fallback == 0 && !strings.Contains(label, "slice"):
			fallback = p.Grams
		}
	}
	return fallback, fallback > 0
}

func (e *Estimator) per100(item *Item, line Line, found []Food, mods []ModifierRow, info GroupInfo) {
	lo, hi := info.KcalPerGram[0]*100, info.KcalPerGram[1]*100
	model := line.Per100
	modelOK := model.Known() && model.EnergyConsistent() && model[Kcal] >= lo*(1-bandLeeway) && model[Kcal] <= hi*(1+bandLeeway)
	var table *Food
	for i := range found {
		if found[i].Match >= foodLikely && found[i].Per100.Known() {
			table = &found[i]
			break
		}
	}
	var chosen Nutrients
	sigma := sigmaGroup
	filler := Nutrients(nil)
	switch {
	case table != nil && table.Match >= foodSure:
		chosen, sigma = table.Per100.Clone(), sigmaTable
	case table != nil && modelOK && withinShare(table.Per100[Kcal], model[Kcal], sameEnergyShare):
		chosen, sigma = table.Per100.Clone(), sigmaTable
	case modelOK:
		chosen, sigma = model.Clone(), sigmaMatch
		if table != nil {
			filler = table.Per100
			item.Approx = true
		}
	case table != nil:
		chosen, sigma = table.Per100.Clone(), sigmaMatch
	default:
		if profile, ok := e.Tables.Profile(item.Group); ok {
			chosen, sigma = profile, sigmaGroup
			item.Approx = true
		}
	}
	if chosen == nil {
		chosen = Nutrients{Kcal: (lo + hi) / 2}
		item.Approx = true
	}
	if table != nil && chosen[Kcal] == table.Per100[Kcal] {
		item.FoodID, item.FoodName, item.Table = table.ID, table.Name, table.Per100.Clone()
	}
	if filler == nil && !chosen.hasMicros() {
		filler = e.profileFor(item, found)
		item.Approx = item.Approx || filler != nil
	}
	chosen = fillMicros(chosen, filler)
	chosen = applyModifiers(chosen, mods)
	chosen = clampEnergy(chosen, lo, hi)
	item.Per100, item.Per100Sigma = chosen, sigma
	item.Per100Lo = max(lo, chosen[Kcal]*math.Exp(-intervalZ*sigma))
	item.Per100Hi = min(hi, chosen[Kcal]*math.Exp(intervalZ*sigma))
	if item.Per100Lo > item.Per100Hi {
		item.Per100Lo, item.Per100Hi = chosen[Kcal]*math.Exp(-intervalZ*sigma), chosen[Kcal]*math.Exp(intervalZ*sigma)
	}
}

func (e *Estimator) profileFor(item *Item, found []Food) Nutrients {
	for _, f := range found {
		if f.Match >= foodLikely && f.Per100.hasMicros() {
			return f.Per100
		}
	}
	p, ok := e.Tables.Profile(item.Group)
	if !ok {
		return nil
	}
	return p
}

func (n Nutrients) hasMicros() bool {
	for k := range n {
		switch k {
		case Kcal, Protein, Fat, Carbs, Fiber:
		default:
			return true
		}
	}
	return false
}

func fillMicros(chosen, source Nutrients) Nutrients {
	if source == nil || source[Kcal] <= 0 {
		return chosen
	}
	k := chosen[Kcal] / source[Kcal]
	for key, v := range source {
		if _, ok := chosen[key]; ok {
			continue
		}
		if key == waterKey {
			chosen[key] = v
			continue
		}
		chosen[key] = math.Round(v*k*roundTo) / roundTo
	}
	return chosen
}

func withinShare(a, b, share float64) bool { return math.Abs(a-b) <= b*share }

func applyModifiers(n Nutrients, mods []ModifierRow) Nutrients {
	out := n.Clone()
	for _, m := range mods {
		if m.FatFactor != 1 && out[Fat] > 0 {
			delta := out[Fat] * (m.FatFactor - 1)
			out[Fat] += delta
			out[Kcal] += kcalPerFat * delta
		}
		if m.SugarFactor != 1 && out[Carbs] > 0 {
			share := defaultSugarPart
			if s, ok := out[Sugar]; ok {
				share = min(1, s/out[Carbs])
			}
			delta := -out[Carbs] * share * (1 - m.SugarFactor)
			out[Carbs] += delta
			out[Kcal] += kcalPerCarbs * delta
			if s, ok := out[Sugar]; ok {
				out[Sugar] = s + delta
			}
		}
	}
	out[Kcal] = max(out[Kcal], 0)
	return out
}

func clampEnergy(n Nutrients, lo, hi float64) Nutrients {
	k := n[Kcal]
	if k <= 0 {
		return n
	}
	switch {
	case lo > 0 && k < lo:
		return n.Scale(lo / k)
	case hi > 0 && k > hi:
		return n.Scale(hi / k)
	}
	return n
}
