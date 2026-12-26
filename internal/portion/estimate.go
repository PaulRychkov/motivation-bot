package portion

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	foodsCompared    = 5
	foodLikely       = 0.45
	foodSure         = 0.95
	otherState       = 0.7
	sameEnergyShare  = 0.25
	bandLeeway       = 0.15
	searchParallel   = 16
	defaultSugarPart = 0.5
	waterKey         = "water"
	alcoholKey       = "alcohol"
	alcoholTrace     = 0.5
	englishSizes     = "small medium large big little mini standard portion piece serving"
	englishCuts      = "slice slices pieces chunk chunks cube cubes wedge wedges stick sticks strip strips fillet fillets filet half halves ring rings floret florets segment segments bite bites leaf leaves"
	rangedSigmaLeast = 0.08
	rangedSigmaMost  = 0.7
	packLeeway       = 1.5
	howLast          = "как в прошлый раз"
	howGuessed       = "вес штуки — оценка бота"
	howPackGuessed   = "вес упаковки — оценка бота"
	howWholePiece    = "штука не меньше обычной порции"
	howPart          = "обычный вес"
	howSlice         = "ломтик"
	pieceGuessMost   = 2000

	originSaid        = "цифра из твоих слов"
	originGiven       = "состав передан с блюдом"
	originLabel       = "состав от производителя: "
	originBase        = "состав из базы блюд: "
	originTableUSDA   = "состав: таблица USDA, "
	originGroupMiddle = "в базе нет, состав по группе: "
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
	Contents []string      `json:"-"`
}

type Catalogue interface {
	Search(ctx context.Context, query string, limit int) ([]Food, error)
}

type LastPortion struct {
	Grams  float64
	Piece  float64
	Per100 Nutrients

	Measured bool
}

type Label struct {
	Title  string  `json:"title,omitempty"`
	Pack   float64 `json:"pack,omitempty"`
	Piece  float64 `json:"piece,omitempty"`
	Pieces float64 `json:"pieces,omitempty"`
	Source string  `json:"source,omitempty"`
	Sized  bool    `json:"sized,omitempty"`
}

func (l Label) Known() bool { return l.Source != "" }

func (l Label) piece(parts float64) float64 {
	switch {
	case l.Piece > 0:
		return l.Piece
	case l.Pack > 0 && l.Pieces > 1:
		return l.Pack / l.Pieces
	case l.Pack > 0 && parts > 1:
		return l.Pack / parts
	}
	return 0
}

type History interface {
	Last(dish string, same bool) (LastPortion, bool)
}

type Line struct {
	Name       string     `json:"name"`
	English    string     `json:"english,omitempty"`
	Brand      string     `json:"brand,omitempty"`
	Amount     string     `json:"amount,omitempty"`
	Addition   bool       `json:"addition,omitempty"`
	Label      Label      `json:"label,omitzero"`
	Grams      float64    `json:"grams,omitempty"`
	Count      float64    `json:"count,omitempty"`
	Group      string     `json:"group,omitempty"`
	State      string     `json:"state,omitempty"`
	Flags      []string   `json:"flags,omitempty"`
	Per100     Nutrients  `json:"per_100,omitempty"`
	Guess      float64    `json:"guess,omitempty"`
	GuessLow   float64    `json:"guess_low,omitempty"`
	GuessHigh  float64    `json:"guess_high,omitempty"`
	PieceGuess float64    `json:"piece_guess,omitempty"`
	PackGuess  float64    `json:"pack_guess,omitempty"`
	Query      string     `json:"query,omitempty"`
	Processing Processing `json:"processing,omitempty"`
	Generic    string     `json:"generic,omitempty"`
	Cafe       bool       `json:"cafe,omitempty"`
	Appraisal  *Appraisal `json:"appraisal,omitempty"`
}

func (l Line) known() (name, brand string) {
	if generic := strings.TrimSpace(l.Generic); generic != "" {
		return generic, ""
	}
	return l.Name, l.Brand
}

func (t *Tables) formsOf(line Line, group Group) []wording {
	forms := t.wordings(line.known())
	if strings.TrimSpace(line.Generic) == "" || !line.Label.Known() {
		return forms
	}
	if _, fit := t.usualOf(forms, group); fit > 0 {
		return forms
	}
	return t.wordings(line.Name, line.Brand)
}

type Estimator struct {
	Tables        *Tables
	Foods         Catalogue
	History       History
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
				found[i], errs[i] = e.search(searching, line)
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

func (e *Estimator) search(ctx context.Context, line Line) ([]Food, error) {
	if query := strings.TrimSpace(line.Query); query != "" {
		return e.Foods.Search(ctx, query, foodsCompared)
	}
	var found []Food
	group := e.Tables.groupOf(line)
	state := ParseState(line.State)
	if state == StateUnknown {
		state = StateNamed(line.Name)
	}
	dish := e.Tables.compoundOf(line.English, line.Brand)
	for _, forms := range [][]wording{e.Tables.wordings(line.known()), e.Tables.heads(line.English, line.Brand+" "+englishSizes)} {
		results, errs := e.searchForms(ctx, forms)
		for i, form := range forms {
			if errs[i] != nil {
				return found, errs[i]
			}
			for _, f := range results[i] {
				if f.Per100[alcoholKey] > alcoholTrace && f.Match < foodSure || form.exact && f.Match < sameStem || e.Tables.dressing(f, group) || dish.partOnly(f) && !e.Tables.belongs(f, group) {
					continue
				}
				f.Match = form.score(f.Match)
				if !state.Fits(f.English) {
					f.Match *= otherState
				}
				if e.Tables.foreign(f, group) && !form.sameName(f.Match) {
					if form.weight < whole {
						continue
					}
					f.Match *= foreignGroup
				}
				found = append(found, f)
			}
		}
		slices.SortStableFunc(found, func(a, b Food) int { return cmp.Compare(b.Match, a.Match) })
		if len(found) > 0 && found[0].Match >= foodSure {
			return found, nil
		}
	}
	if _, score := e.Tables.compositionOf(e.Tables.formsOf(line, group), group); score >= dishMatchSure {
		return found, nil
	}
	if food, ok := e.mixture(ctx, line); ok {
		found = append([]Food{food}, found...)
	}
	return found, nil
}

func (e *Estimator) searchForms(ctx context.Context, forms []wording) ([][]Food, []error) {
	results := make([][]Food, len(forms))
	errs := make([]error, len(forms))
	var wg sync.WaitGroup
	for i, form := range forms {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.Foods.Search(ctx, form.text(), foodsCompared)
		}()
	}
	wg.Wait()
	return results, errs
}

func (e *Estimator) One(line Line, found []Food) Item {
	item := e.build(line, found)
	if line.Appraisal.usable() {
		item.appraise(*line.Appraisal)
	}
	return item
}

type reading struct {
	line     Line
	amount   Amount
	forms    []wording
	mods     []ModifierRow
	scale    float64
	share    float64
	same     bool
	dish     DishRow
	match    float64
	portion  PortionRow
	portions bool
	found    []Food
	last     LastPortion
	known    bool
	poured   bool
	powder   PowderRow
	dry      bool
	drunk    bool
	left     float64
}

func (e *Estimator) read(line Line, found []Food) (reading, Item) {
	t := e.Tables
	nameMods, nameRest := t.FindModifiers(words(line.Name))
	nameSizing := t.ReadSizes(nameRest)
	amount := t.ParseAmount(line.Amount)
	if unit, one := measureOfName(line.Name); one && !amount.told() && line.Grams == 0 && line.Guess == 0 && line.Count == 0 {
		amount.Count, amount.Unit = whole, unit
	}
	mods, rest := t.FindModifiers(append(append(append([]string{}, nameSizing.Remain...), words(line.Amount)...), words(strings.Join(line.Flags, " "))...))
	forms := t.formsOf(line, t.groupOf(line))
	if left := dropStop(rest); len(forms) == 0 && len(left) > 0 && !mentions(line.Name, line.Brand) {
		forms = []wording{{tokens: left, weight: whole}}
	}
	r := reading{
		line: line, amount: amount, forms: forms, mods: distinct(append(nameMods, mods...)), found: found,
		scale: amount.Sizing.Scale, share: amount.Share, same: amount.Sizing.Same || nameSizing.Same,
	}
	if !nameSizing.repeats(amount.Sizing) {
		r.scale, r.share = r.scale*nameSizing.Scale, r.share*nameSizing.Share
	}
	r.readLeftLiquid()
	item := Item{
		Name: strings.TrimSpace(line.Name), Dish: DishKey(t, line.Name), Group: t.groupOf(line), State: ParseState(line.State),
		Processing: line.Processing, Flags: line.Flags, Generic: strings.TrimSpace(line.Generic), Told: &line,
	}
	r.powder, r.dry, r.drunk = t.formOf(line, amount)
	switch {
	case r.dry:
		item.Group = r.powder.Group
		r.found = slices.DeleteFunc(slices.Clone(found), func(f Food) bool { return !dryFood(f) })
	case r.drunk:
		r.found = slices.DeleteFunc(slices.Clone(found), dryFood)
	}
	r.dish, r.match = t.compositionOf(forms, item.Group)
	portion, score := t.usualOf(forms, item.Group)
	if single, fit := t.dishOf(forms, item.Group, DishRow.Single); fit > score {
		portion, score = single.portion(), fit
	}
	if t.sauceNamed(line) {
		if !carries(r.dish.Group) {
			r.dish, r.match = DishRow{}, 0
		}
		if !carries(portion.Group) {
			portion, score = PortionRow{}, 0
		}
	}
	r.portion, r.portions = portion, score > 0
	switch {
	case r.dry || item.Group != OtherFood:
	case r.match > 0:
		item.Group = r.dish.Group
	case r.portions:
		item.Group = r.portion.Group
	}
	r.last, r.known = lastOf(e.History, item.Dish, r.same)
	r.known = r.known && (!r.last.Per100.Known() || r.sameForm(r.last.Per100))
	if r.last.Measured && !r.same && (amount.Sizing.scaled() || nameSizing.scaled()) {
		r.known = false
	}
	r.poured = e.poured(item) || !r.dry && r.match >= dishMatchSure && r.dish.Group == Drinks
	return r, item
}

func (t *Tables) usualOf(forms []wording, group Group) (PortionRow, float64) {
	portion, score := t.portionOf(forms, group)
	if served, fit := t.dishOf(forms, group, DishRow.Served); fit > 0 && fit >= score {
		return served.portion(), fit
	}
	return portion, score
}

func (e *Estimator) poured(item Item) bool {
	switch item.Group {
	case Drinks:
		return true
	case Dairy, ReadyDishes:
		density := e.Tables.Density([]string{item.Name}, item.Group, item.State, KindLiquid)
		return density.Origin == originTable && density.Row != nil && density.Row.Kind == KindLiquid
	}
	return false
}

func (s Sizing) scaled() bool {
	return slices.ContainsFunc(s.Rows, func(row SizeRow) bool { return row.Kind == sizeScaleKind })
}

func (s Sizing) repeats(other Sizing) bool {
	return slices.ContainsFunc(s.Found, func(word string) bool {
		return slices.ContainsFunc(other.Found, func(w string) bool { return closeness(word, w) > 0 })
	})
}

func distinct(mods []ModifierRow) []ModifierRow {
	var out []ModifierRow
	for _, m := range mods {
		if !slices.ContainsFunc(out, func(known ModifierRow) bool { return known.Source == m.Source && known.Kind == m.Kind }) {
			out = append(out, m)
		}
	}
	return out
}

func (e *Estimator) build(line Line, found []Food) Item {
	r, item := e.read(line, found)
	info, _ := e.Tables.Group(item.Group)
	e.per100(&item, r, info)
	e.grams(&item, r)
	if last := r.last.Per100; r.known && !r.dry && (r.same || item.Evidence == EvidenceLast) && !line.Per100.Known() && last.Known() && info.holds(last[Kcal]) {
		item.Per100, item.Per100Sigma = last.Clone(), sigmaLast
		item.band(info)
	}
	if r.amount.Kcal > 0 || r.amount.Kcal100 > 0 {
		item.say(r)
	}
	if r.left > 0 {
		item.Basis += fmt.Sprintf(", без несъеденного соуса или бульона: −%.0f %%", r.left*100)
	}
	return item
}

func (g GroupInfo) holds(kcal float64) bool {
	return kcal >= g.KcalPerGram[0]*100 && kcal <= g.KcalPerGram[1]*100
}

func (i *Item) band(info GroupInfo) {
	lo, hi := info.KcalPerGram[0]*100, info.KcalPerGram[1]*100
	low, high := i.Per100[Kcal]*math.Exp(-intervalZ*i.Per100Sigma), i.Per100[Kcal]*math.Exp(intervalZ*i.Per100Sigma)
	i.Per100Lo, i.Per100Hi = max(lo, low), min(hi, high)
	if i.Per100Lo > i.Per100Hi {
		i.Per100Lo, i.Per100Hi = low, high
	}
}

func (i *Item) say(r reading) {
	have := i.Per100[Kcal]
	want := r.amount.Kcal100
	if ml := r.millilitres(); want > 0 && ml > 0 && i.Grams.Mid > 0 {
		want *= ml / i.Grams.Mid
	}
	if want == 0 && i.Grams.Mid > 0 {
		want = r.amount.Kcal * r.share / i.Grams.Mid * 100
	}
	for _, m := range r.mods {
		want *= m.Energy
	}
	if have <= 0 || want <= 0 {
		return
	}
	i.Per100, i.Per100Sigma = i.Per100.Scale(want/have), sigmaStated
	i.Per100Lo, i.Per100Hi = want, want
	i.Origin = originSaid
	if r.amount.Kcal100 == 0 {
		i.Evidence = EvidenceStated
	}
}

func (r reading) millilitres() float64 {
	if r.poured && r.amount.ML == 0 {
		return r.amount.inLitres()
	}
	return r.amount.ML
}

func (t *Tables) AmountOf(line Line) (said Amount, poured float64) {
	r, item := (&Estimator{Tables: t}).read(line, nil)
	r.amount.ML = r.millilitres()
	return r.amount, t.Density([]string{item.Name}, item.Group, item.State, KindLiquid).weightOf(r.amount.ML)
}

func countOrOne(count float64) float64 {
	if count > 0 {
		return count
	}
	return whole
}

func (e *Estimator) grams(item *Item, r reading) {
	t, line, amount := e.Tables, r.line, r.amount
	set := func(ev Evidence, mid, sigma float64, basis string) {
		item.Evidence, item.Grams, item.Basis = ev, NewInterval(mid, sigma), basis
	}
	count := amount.Count
	if count == 0 && line.Count > 0 {
		count = line.Count
	}
	if grams, basis, ok := r.byNutrient(item); ok {
		set(EvidenceStated, grams, sigmaStated, basis)
		return
	}
	ml := r.millilitres()
	switch {
	case line.Grams > 0:
		set(EvidenceStated, line.Grams, sigmaStated, fmt.Sprintf("%s г", number(line.Grams)))
		return
	case amount.Grams > 0:
		set(EvidenceStated, amount.Grams, sigmaStated, fmt.Sprintf("%s г", number(amount.Grams)))
		return
	case ml > 0:
		d := t.Density([]string{item.Name}, item.Group, item.State, KindLiquid)
		sigma := sigmaStated
		if d.Origin != originTable {
			sigma = math.Hypot(sigmaStated, d.LogSigma)
		}
		set(EvidenceStated, d.weightOf(ml), sigma, fmt.Sprintf("%s мл", number(ml)))
		return
	}
	if mid, basis := e.labelled(item, r, count); mid > 0 {
		set(EvidenceStated, mid, sigmaStated, basis)
		return
	}
	if r.dry {
		if mid, evidence, basis, ok := e.dryGrams(r, count); ok {
			sigma := sigmaGroup
			if evidence == EvidenceCount {
				sigma = sigmaCount
				item.Pieces = count * r.share
			}
			set(evidence, mid, sigma, basis)
			if evidence == EvidenceUsual {
				item.Scale = r.scale * r.share
			}
			return
		}
	}
	times := countOrOne(count)
	if count > 0 || amount.OfPack || amount.partOfOne() {
		if each, how, ok := e.pieceGrams(item, r); ok {
			evidence, sigma, scale := EvidenceCount, sigmaCount, r.scale
			switch how {
			case howLast:
				evidence, sigma = EvidenceLast, sigmaLast
			case howWholePiece, howPart:
				evidence, sigma = EvidenceUsual, sigmaGroup
			case howGuessed, howPackGuessed:
				evidence, sigma, scale = EvidenceUsual, sigmaGroup, whole
			}
			set(evidence, times*each*scale*r.share, sigma, countBasis(times*r.share, each*scale, amount.Sizing.Found, how))
			item.Pieces = times * r.share
			return
		}
	}
	if line.Guess > 0 && (line.GuessLow > 0 || line.GuessHigh > 0) {
		item.Evidence, item.Grams = EvidencePhoto, rangedInterval(line.Guess, line.GuessLow, line.GuessHigh)
		item.Basis = fmt.Sprintf("по фото, %s г (%s–%s)", number(item.Grams.Mid), number(item.Grams.Low), number(item.Grams.High))
		return
	}
	share, unweighed := r.share, amount.OfPack && amount.Share > 0 && amount.Share < whole
	if unweighed {
		share /= amount.Share
	}
	mult := r.scale * share * times
	if r.known {
		set(EvidenceLast, r.last.Grams*mult, sigmaLast, fmt.Sprintf("как в прошлый раз, %s г", number(r.last.Grams*mult)))
		item.Scale = mult
		return
	}
	usual, sigma, ok := r.portion, r.portion.Sigma(), r.portions
	if line.Addition {
		if grams, how := e.addition(item, r); grams > 0 {
			set(EvidenceUsual, grams*mult, sigmaGroup, how)
			item.Scale = mult
			return
		}
	}
	if !ok {
		usual, ok = t.GroupPortion(item.Group)
		sigma = max(usual.Sigma(), sigmaGroup)
	}
	if !ok {
		set(EvidenceGuess, max(1, line.Guess), sigmaGuess, "порция неизвестна")
		return
	}
	unknownPieces := times > 1 && amount.Unit != UnitPortion && amount.Unit != UnitPack && !amount.Unit.Volumetric()
	if unknownPieces {
		mult = r.scale * r.share * countOrOne(amount.Each)
	}
	item.Scale = mult
	item.Evidence, item.Basis = EvidenceUsual, usualBasis(usual, usual.Mid*mult, amount.Sizing.Found)
	if unweighed {
		item.Basis += ", вес упаковки неизвестен"
	}
	if unknownPieces {
		item.Basis += pieceless(times, amount.Each)
	}
	item.Grams = Interval{Low: usual.Low * mult, Mid: usual.Mid * mult, High: usual.High * mult, Sigma: sigma}
}

func pieceless(count, each float64) string {
	if each > whole {
		return fmt.Sprintf(": по порции на каждую из %s, вес одной штуки неизвестен", number(each))
	}
	return fmt.Sprintf(": %s шт вместе, вес одной штуки неизвестен", number(count))
}

func (e *Estimator) labelled(item *Item, r reading, count float64) (float64, string) {
	label, amount := r.line.Label, r.amount
	if !label.Known() || count > 0 && amount.Unit.Volumetric() {
		return 0, ""
	}
	piece, scale := label.piece(amount.Parts), r.scale
	if label.Sized {
		scale = whole
	}
	tell := func(times, each float64, what string) (float64, string) {
		return times * each * scale, fmt.Sprintf("%s %s по %s г", number(times), what, number(each))
	}
	switch {
	case amount.Parts > 1 && piece > 0:
		item.Pieces = count
		return tell(count, piece, "шт")
	case amount.Unit == UnitPack && label.Pack > 0 && (count > 0 || amount.OfPack), amount.OfPack && label.Pack > 0:
		item.Pieces = countOrOne(count) * r.share
		return tell(item.Pieces, label.Pack, "уп.")
	case count > 0 && piece > 0:
		item.Pieces = count * r.share
		return tell(item.Pieces, piece, "шт")
	case count > 0 && label.Pack > 0 && amount.Unit.part():
		return 0, ""
	case count > 0 && label.Pack > 0:
		if _, score := e.Tables.pieceOf(r.forms, amount.Unit); score > 0 && !amount.Single || !e.oneToAPack(item, r) {
			return 0, ""
		}
		item.Pieces = count * r.share
		return tell(item.Pieces, label.Pack, "уп.")
	case count == 0 && label.Pack > 0 && (amount.Share < whole || e.oneToAPack(item, r)):
		item.Pieces = r.share
		return tell(r.share, label.Pack, "уп.")
	case count == 0 && piece > 0 && (label.Pack == 0 || e.pieceIsAPortion(item, r, piece)):
		item.Pieces = r.share
		return tell(r.share, piece, "шт")
	}
	return 0, ""
}

func (e *Estimator) usualFor(item *Item, r reading) (PortionRow, bool) {
	if r.portions {
		return r.portion, true
	}
	return e.Tables.GroupPortion(item.Group)
}

func (e *Estimator) pieceIsAPortion(item *Item, r reading, piece float64) bool {
	usual, known := e.usualFor(item, r)
	return !known || piece*packLeeway >= usual.Low
}

func (e *Estimator) oneToAPack(item *Item, r reading) bool {
	usual, known := e.usualFor(item, r)
	return r.line.Label.Pieces <= 1 && (!known || r.line.Label.Pack <= packLeeway*usual.High)
}

const additionSlices = 3.0

func (e *Estimator) addition(item *Item, r reading) (float64, string) {
	if vegetable(item.Group) {
		if piece, fit := e.Tables.pieceOf(r.forms, UnitSlice); fit > 0 && piece.Unit == pieceSliceUnit {
			return additionSlices * piece.Grams, fmt.Sprintf("добавка к блюду, %s ломтика по %s г", number(additionSlices), number(piece.Grams))
		}
	}
	ml, ok := e.Tables.MeasureML(UnitTablespoon)
	if !ok {
		return 0, ""
	}
	kind := KindBulk
	if item.Group == Sauces || item.Group == Oils {
		kind = KindLiquid
	}
	grams := ml * e.Tables.Density([]string{item.Name}, item.Group, item.State, kind).GramsPerML
	return grams, fmt.Sprintf("добавка к блюду, столовая ложка %s г", number(grams))
}

func rangedInterval(likely, low, high float64) Interval {
	switch {
	case low <= 0:
		low = likely * likely / max(high, likely)
	case high <= 0:
		high = likely * likely / min(low, likely)
	}
	low, high = min(low, likely), max(high, likely)
	sigma := max(rangedSigmaLeast, min(math.Log(high/low)/(2*intervalZ), rangedSigmaMost))
	return Interval{Low: low, Mid: likely, High: high, Sigma: sigma}
}

func lastOf(history History, dish string, same bool) (LastPortion, bool) {
	if history == nil || dish == "" {
		return LastPortion{}, false
	}
	last, ok := history.Last(dish, same)
	return last, ok && last.Grams > 0
}

func usualBasis(row PortionRow, grams float64, sizes []string) string {
	kind := "обычная порция"
	if row.Context == contextCanteen {
		kind = "столовская порция"
	}
	said := strings.Join(sizes, ", ")
	switch {
	case said == "":
		return fmt.Sprintf("%s, %s г", kind, number(grams))
	case number(grams) == number(row.Mid):
		return fmt.Sprintf("%s, %s г (%s)", kind, number(grams), said)
	}
	return fmt.Sprintf("%s %s г, со словами «%s» — %s г", kind, number(row.Mid), said, number(grams))
}

func countBasis(count, each float64, sizes []string, how string) string {
	what := "шт"
	if how == howPackGuessed {
		what = "уп."
	}
	out := fmt.Sprintf("%s %s по %s г", number(count), what, number(each))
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

func (e *Estimator) pieceGrams(item *Item, r reading) (float64, string, bool) {
	t, unit := e.Tables, r.amount.Unit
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
	forms, group := r.forms, item.Group
	if len(r.amount.Like) > 0 {
		forms, group = []wording{{tokens: r.amount.Like, weight: whole}}, OtherFood
	}
	piece, fit := t.pieceOf(forms, unit)
	dish, score := t.dishOf(forms, group, func(row DishRow) bool { return dishUnitFits(row, unit) })
	if score > 0 && score >= fit {
		return t.wholePiece(r, forms, group, dish.Mid, "", score)
	}
	if fit > 0 {
		how := ""
		if piece.Edible {
			how = "съедобная часть"
		}
		return t.wholePiece(r, forms, group, piece.Grams, how, fit)
	}
	if len(r.amount.Like) > 0 {
		return 0, "", false
	}
	if grams, ok := t.unitGramsOf(forms, unit); ok {
		return t.wholePiece(r, forms, group, grams, "", dishMatchLeast)
	}
	if r.same && r.last.Piece > 0 {
		return r.last.Piece, howLast, true
	}
	if guess := r.line.PackGuess; guess > 0 && guess <= pieceGuessMost && unit == UnitPack {
		return guess, howPackGuessed, true
	}
	if guess := r.line.PieceGuess; guess > 0 && guess <= pieceGuessMost && unit != UnitPortion && unit != UnitPack {
		return t.wholePiece(r, forms, group, guess, howGuessed, dishMatchLeast)
	}
	if unit == UnitPiece {
		if grams, ok := t.slicedByNature(forms, group); ok {
			return grams, howSlice, true
		}
	}
	if unit.part() {
		for _, f := range r.found {
			if grams, ok := partOfFood(f, unit); ok && f.Match >= foodLikely {
				return grams, "по таблице продуктов", true
			}
		}
		if grams, ok := t.partGrams(unit, group); ok {
			return grams, howPart, true
		}
	}
	if r.portions || r.same && r.known {
		return 0, "", false
	}
	most, _ := t.GroupPortion(item.Group)
	for _, f := range r.found {
		if f.Match < foodLikely {
			continue
		}
		if grams, ok := foodPieceGrams(f, unit); ok && grams <= most.High {
			return grams, "по таблице продуктов", true
		}
	}
	return 0, "", false
}

var partStems = []string{"кусоч", "дольк", "ломт", "квадрат"}

func baked(group Group) bool { return group == Sweets || group == RefinedGrains }

func (t *Tables) wholePiece(r reading, forms []wording, group Group, grams float64, how string, match float64) (float64, string, bool) {
	usual, fit := t.usualOf(forms, group)
	if fit < match || !baked(usual.Group) || grams >= usual.Low || r.amount.Unit.cut() || startsAny(words(r.line.Name+" "+r.line.Amount), partStems) {
		return grams, how, true
	}
	return usual.Mid, howWholePiece, true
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
		case unit == UnitPiece && strings.Contains(label, "medium"):
			return p.Grams, true
		case unit == UnitPiece && fallback == 0 && !strings.Contains(label, "slice"):
			fallback = p.Grams
		}
	}
	return fallback, fallback > 0
}

func (e *Estimator) per100(item *Item, r reading, info GroupInfo) {
	lo, hi := info.KcalPerGram[0]*100, info.KcalPerGram[1]*100
	given := r.line.Per100
	givenOK := given.Known() && given.EnergyConsistent() && (r.line.Label.Known() || given[Kcal] >= lo*(1-bandLeeway) && given[Kcal] <= hi*(1+bandLeeway))
	var table *Food
	for i := range r.found {
		if r.found[i].Match >= foodLikely && r.found[i].Per100.Known() {
			table = &r.found[i]
			break
		}
	}
	var chosen, filler Nutrients
	sigma := sigmaGroup
	mods := r.mods
	switch {
	case givenOK && r.line.Label.Known():
		chosen, sigma, item.Origin = given.Clone(), sigmaStated, originLabel+r.line.Label.Source
		lo, hi, mods = 0, 0, nil
	case r.dry:
		chosen, sigma, item.Origin = r.powder.Per100.Clone(), sigmaTable, powderOrigin(r.powder)
		lo, hi = 0, 0
	case givenOK:
		chosen, sigma, item.Origin = given.Clone(), sigmaTable, originGiven
	case r.match > 0 && (table == nil || r.match >= dishMatchSure || r.match >= table.Match):
		chosen, sigma, item.Origin = r.dish.Per100.Clone(), sigmaTable, originBase+r.dish.NameRU
		mods = apart(mods, r.dish.NameRU)
		if own, ok := e.Tables.Group(r.dish.Group); ok {
			lo, hi = own.KcalPerGram[0]*100, own.KcalPerGram[1]*100
		}
		if r.match < dishMatchSure {
			sigma, item.Approx = sigmaMatch, true
		}
	case table != nil && len(table.Contents) > 0:
		chosen, sigma, item.Origin, item.Approx = table.Per100.Clone(), sigmaMatch, originByContents+table.Name, true
		lo, hi = 0, 0
	case table != nil:
		chosen, sigma, item.Origin = table.Per100.Clone(), sigmaTable, originTableUSDA+table.Name
		mods = withoutNamedFat(apart(mods, table.Name), table.English)
		item.FoodID, item.FoodName, item.Table = table.ID, table.Name, table.Per100.Clone()
		if table.Match < foodSure {
			sigma, item.Approx = sigmaMatch, true
		}
	default:
		if profile, ok := e.Tables.Profile(item.Group); ok {
			chosen = profile
		} else {
			chosen = Nutrients{Kcal: (lo + hi) / 2}
		}
		item.Approx, item.Origin = true, originGroupMiddle+info.Title
	}
	if table != nil && withinShare(table.Per100[Kcal], chosen[Kcal], sameEnergyShare) {
		filler = table.Per100
	}
	if filler == nil && !chosen.hasMicros() && !r.dry {
		filler = e.profileFor(item, r.found)
	}
	own := chosen.Clone()
	chosen = fillMicros(chosen, filler)
	if _, watery := r.powder.Per100[waterKey]; r.dry && !watery {
		delete(chosen, waterKey)
	}
	chosen = applyModifiers(chosen, own, mods)
	if hi > 0 {
		chosen = clampEnergy(chosen, lo, hi)
	}
	item.Per100, item.Per100Sigma = chosen, sigma
	item.band(info)
}

var addedFatWords = []string{"oil", "butter", "margarine", "lard", "shortening", "fried"}

func withoutNamedFat(mods []ModifierRow, english string) []ModifierRow {
	name := words(english)
	none := slices.Contains(name, "no") && slices.Contains(name, "fat") || slices.Contains(name, "nonfat") || containsAll(name, "fat", "free")
	added := !none && (slices.ContainsFunc(addedFatWords, func(w string) bool { return slices.Contains(name, w) }) || containsAll(name, "fat", "added"))
	return slices.DeleteFunc(slices.Clone(mods), func(m ModifierRow) bool {
		return added && m.FatFactor > 1 || none && m.FatFactor < 1
	})
}

func containsAll(list []string, want ...string) bool {
	for _, w := range want {
		if !slices.Contains(list, w) {
			return false
		}
	}
	return true
}

func apart(mods []ModifierRow, name string) []ModifierRow {
	return slices.DeleteFunc(slices.Clone(mods), func(m ModifierRow) bool { return m.within(name) })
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
		case Kcal, Protein, Fat, Carbs, Fiber, AddedSugar:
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

func applyModifiers(n, own Nutrients, mods []ModifierRow) Nutrients {
	out := n.Clone()
	for _, m := range mods {
		if m.Energy != 1 {
			out = out.Scale(m.Energy)
		}
		if m.FatFactor != 1 && out[Fat] > 0 {
			delta := out[Fat] * (m.FatFactor - 1)
			out[Fat] += delta
			out[Kcal] += kcalPerFat * delta
		}
		if m.SugarFactor != 1 && out[Carbs] > 0 {
			share := defaultSugarPart
			if s, ok := own[AddedSugar]; ok && own[Carbs] > 0 {
				share = min(1, s/own[Carbs])
			} else if s, ok := own[Sugar]; ok && own[Carbs] > 0 {
				share = min(1, s/own[Carbs])
			}
			delta := -out[Carbs] * share * (1 - m.SugarFactor)
			out[Carbs] += delta
			out[Kcal] += kcalPerCarbs * delta
			for _, key := range []string{Sugar, AddedSugar} {
				if s, ok := out[key]; ok {
					out[key] = max(0, s+delta)
				}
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
