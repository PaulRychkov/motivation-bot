package portion

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type Verdict string

const (
	VerdictLower  Verdict = "lower"
	VerdictHigher Verdict = "higher"
	VerdictRight  Verdict = "right"
	VerdictTotal  Verdict = "total"
	VerdictEdit   Verdict = "edit"
	VerdictItem   Verdict = "item"
	VerdictReread Verdict = "reread"
)

const (
	firstStepLeast    = 0.12
	nextStepLeast     = 0.08
	slackStep         = 0.1625
	itemStepLeast     = 0.12
	itemMatchMoreThan = 0.5
	solveRounds       = 80
	solveReach        = 80.0
	widenGuard        = 40
	kcalTolerance     = 0.4
	minGramsAfterSet  = 1.0
	closedWeight      = 3.0
	ownShare          = 0.1
)

var (
	ErrNothingToRevise = errors.New("нечего пересчитывать")
	ErrUnknownItem     = errors.New("в этой еде нет такого продукта")
	ErrUnknownVerdict  = errors.New("неизвестный вердикт")
)

type Step struct {
	Verdict Verdict   `json:"verdict"`
	Item    string    `json:"item,omitempty"`
	Before  float64   `json:"before"`
	After   float64   `json:"after"`
	At      time.Time `json:"at"`
}

type Estimate struct {
	Items   []Item  `json:"items"`
	First   float64 `json:"first"`
	Lower   float64 `json:"lower,omitempty"`
	Upper   float64 `json:"upper,omitempty"`
	Closed  bool    `json:"closed,omitempty"`
	History []Step  `json:"history,omitempty"`
}

func NewEstimate(items []Item) *Estimate {
	e := &Estimate{Items: items}
	e.First = e.Kcal()
	return e
}

func (e *Estimate) Kcal() float64 { return Sum(e.Items).Kcal }

func (e *Estimate) Totals() Totals { return Sum(e.Items) }

func (e *Estimate) Revised() bool { return len(e.History) > 0 }

type ItemRevision struct {
	Name    string
	Verdict Verdict
	Grams   float64
}

type Revision struct {
	Verdict   Verdict
	TotalKcal float64
	Items     []ItemRevision
}

type Change struct {
	Before Totals
	After  Totals
}

func (e *Estimate) Revise(r Revision, now time.Time) (Change, error) {
	if r.Verdict == "" && r.TotalKcal <= 0 && len(r.Items) == 0 {
		return Change{}, ErrNothingToRevise
	}
	switch r.Verdict {
	case "", VerdictLower, VerdictHigher, VerdictRight:
	default:
		return Change{}, fmt.Errorf("%w: %q", ErrUnknownVerdict, r.Verdict)
	}
	change := Change{Before: e.Totals()}
	for _, ir := range r.Items {
		if err := e.reviseItem(ir, now); err != nil {
			return Change{}, err
		}
	}
	switch {
	case r.TotalKcal > 0:
		before := e.Kcal()
		e.reach(r.TotalKcal)
		e.Lower, e.Upper, e.Closed = 0, 0, true
		e.History = append(e.History, Step{Verdict: VerdictTotal, Before: before, After: e.Kcal(), At: now})
	case r.Verdict == VerdictLower:
		e.step(-1, now)
	case r.Verdict == VerdictHigher:
		e.step(1, now)
	case r.Verdict == VerdictRight:
		e.Closed = true
		e.History = append(e.History, Step{Verdict: VerdictRight, Before: e.Kcal(), After: e.Kcal(), At: now})
	}
	change.After = e.Totals()
	return change, nil
}

func (e *Estimate) find(name string) (int, bool) { return Named(e.titles(), name) }

func (e *Estimate) titles() []string {
	titles := make([]string, len(e.Items))
	for i, it := range e.Items {
		titles[i] = it.Name
	}
	return titles
}

func (e *Estimate) names() string { return strings.Join(e.titles(), "; ") }

func (e *Estimate) reviseItem(r ItemRevision, now time.Time) error {
	i, ok := e.find(r.Name)
	if !ok {
		return fmt.Errorf("%w: «%s», есть: %s", ErrUnknownItem, r.Name, e.names())
	}
	it := &e.Items[i]
	before := e.Kcal()
	switch {
	case r.Grams > 0:
		it.SetGrams(r.Grams)
		e.Closed = false
	case r.Verdict == VerdictLower:
		it.setKcal(it.Kcal() * (1 - max(itemStepLeast, 1-math.Exp(-math.Sqrt(it.Variance())))))
		e.Closed = false
	case r.Verdict == VerdictHigher:
		it.setKcal(it.Kcal() * (1 + max(itemStepLeast, math.Exp(math.Sqrt(it.Variance()))-1)))
		e.Closed = false
	case r.Verdict == VerdictRight:
		it.Sure = true
	default:
		return fmt.Errorf("%w: для «%s» нужен вердикт или граммы", ErrUnknownVerdict, r.Name)
	}
	e.Lower, e.Upper = 0, 0
	e.History = append(e.History, Step{Verdict: VerdictItem, Item: it.Name, Before: before, After: e.Kcal(), At: now})
	return nil
}

func (e *Estimate) EditGrams(index int, grams float64, now time.Time) {
	if index < 0 || index >= len(e.Items) {
		return
	}
	before := e.Kcal()
	e.Items[index].SetGrams(grams)
	e.Lower, e.Upper, e.Closed = 0, 0, false
	e.History = append(e.History, Step{Verdict: VerdictEdit, Item: e.Items[index].Name, Before: before, After: e.Kcal(), At: now})
}

func (e *Estimate) Replace(index int, item Item, now time.Time) {
	if index < 0 || index >= len(e.Items) {
		return
	}
	before := e.Kcal()
	e.Items[index] = item
	e.Lower, e.Upper, e.Closed = 0, 0, false
	e.History = append(e.History, Step{Verdict: VerdictReread, Item: item.Name, Before: before, After: e.Kcal(), At: now})
}

func (e *Estimate) Find(name string) (int, error) {
	i, ok := e.find(name)
	if !ok {
		return 0, fmt.Errorf("%w: «%s», есть: %s", ErrUnknownItem, name, e.names())
	}
	return i, nil
}

type Reading struct {
	Amount     string
	Generic    string
	Brand      string
	Label      Label
	Per100     Nutrients
	PieceGuess float64
	PackGuess  float64
}

func (r Reading) weighs() bool { return r.Label.Known() || r.PieceGuess > 0 || r.PackGuess > 0 }

func (i Item) Line(r Reading) Line {
	out := i.told()
	if r.Amount != "" {
		out.Amount, out.Grams, out.Count = r.Amount, 0, 0
		out.Guess, out.GuessLow, out.GuessHigh = 0, 0, 0
	}
	if r.PieceGuess > 0 {
		out.PieceGuess = r.PieceGuess
	}
	if r.PackGuess > 0 {
		out.PackGuess = r.PackGuess
	}
	if r.Brand != "" {
		out.Brand = r.Brand
	}
	if r.Generic != "" {
		out.Generic = r.Generic
	}
	switch {
	case r.Label.Known():
		out.Label, out.Per100 = r.Label, r.Per100
	case r.Generic != "":
		out.Group, out.State, out.English, out.Query, out.Label, out.Per100 = "", "", "", "", Label{}, nil
	}
	return out
}

func (e *Estimate) Reread(index int, r Reading, read func(Line) Item, now time.Time) {
	if index < 0 || index >= len(e.Items) {
		return
	}
	was := e.Items[index]
	line := was.Line(r)
	anew := r.Amount != "" || r.weighs() && was.Told != nil && !e.judged(was.Name)
	if !anew {
		line.Grams = was.Grams.Mid
	}
	item := read(line)
	if !anew {
		item = item.WeighedAs(was)
		if was.Told != nil {
			told := *item.Told
			told.Grams = was.Told.Grams
			item.Told = &told
		}
	}
	e.Replace(index, item, now)
}

func (i Item) told() Line {
	if i.Told != nil {
		out := *i.Told
		out.Name = i.Name
		return out
	}
	out := Line{Name: i.Name, Group: string(i.Group), State: string(i.State), Flags: i.Flags, Processing: i.Processing, Generic: i.Generic}
	if source, labelled := strings.CutPrefix(i.Origin, originLabel); labelled {
		out.Per100, out.Label = i.Per100.Clone(), Label{Source: source}
		if i.Pieces > 0 {
			out.Label.Piece = i.Grams.Mid / i.Pieces
		}
	}
	return out
}

func (e *Estimate) Forget(index int) {
	if index >= 0 && index < len(e.Items) {
		e.Items = append(e.Items[:index], e.Items[index+1:]...)
	}
}

func (e *Estimate) totalSigma() float64 {
	total := e.Kcal()
	if total <= 0 {
		return 0
	}
	sum := 0.0
	for _, it := range e.Items {
		share := it.Kcal() / total
		sum += share * share * it.Variance()
	}
	return math.Sqrt(sum)
}

func (e *Estimate) plausible() (float64, float64) {
	lo, hi := 0.0, 0.0
	for _, it := range e.Items {
		a, b := it.kcalRange()
		lo += a
		hi += b
	}
	return lo, hi
}

func (e *Estimate) step(direction float64, now time.Time) {
	cur := e.Kcal()
	if cur <= 0 {
		return
	}
	first := len(e.History) == 0
	lo, hi := e.plausible()
	var target float64
	if direction < 0 {
		e.Upper = cur
		switch {
		case e.Lower > 0 && e.Lower < cur*(1-nextStepLeast):
			target = (e.Lower + cur) / 2
		case first:
			target = cur * (1 - max(firstStepLeast, 1-math.Exp(-e.totalSigma())))
		default:
			target = min((lo+cur)/2, cur*(1-nextStepLeast))
		}
		if e.Lower > target {
			e.Lower = 0
		}
	} else {
		e.Lower = cur
		switch {
		case e.Upper > 0 && e.Upper > cur*(1+nextStepLeast):
			target = (e.Upper + cur) / 2
		case first:
			target = cur * (1 + max(firstStepLeast, math.Exp(e.totalSigma())-1))
		default:
			target = max((hi+cur)/2, cur*(1+nextStepLeast))
		}
		if e.Upper > 0 && e.Upper < target {
			e.Upper = 0
		}
	}
	verdict := VerdictLower
	if direction > 0 {
		verdict = VerdictHigher
	}
	e.reach(target)
	e.History = append(e.History, Step{Verdict: verdict, Before: cur, After: e.Kcal(), At: now})
	e.Closed = false
}

func (e *Estimate) reach(target float64) {
	for guard := 0; guard < widenGuard; guard++ {
		lo, hi := e.plausible()
		if target >= lo*(1-1e-9) && target <= hi*(1+1e-9) {
			break
		}
		for i := range e.Items {
			if target < lo {
				e.Items[i].LowSlack += slackStep
			} else {
				e.Items[i].HighSlack += slackStep
			}
		}
	}
	e.spread(target, false)
	if math.Abs(e.Kcal()-target) > kcalTolerance {
		e.spread(target, true)
	}
}

func (e *Estimate) spread(target float64, uniform bool) {
	n := len(e.Items)
	k := make([]float64, n)
	lo := make([]float64, n)
	hi := make([]float64, n)
	dir := make([]float64, n)
	total, umax := 0.0, 0.0
	for i, it := range e.Items {
		k[i] = it.Kcal()
		lo[i], hi[i] = it.kcalRange()
		total += k[i]
	}
	if total <= 0 {
		return
	}
	for i, it := range e.Items {
		dir[i] = k[i] / total * it.Variance()
		if uniform {
			dir[i] = 1
		}
		umax = max(umax, dir[i])
	}
	if umax <= 0 {
		return
	}
	sum := func(t float64) float64 {
		s := 0.0
		for i := range k {
			s += min(hi[i], max(lo[i], k[i]*math.Exp(t*dir[i]/umax)))
		}
		return s
	}
	a, b := -solveReach, solveReach
	for round := 0; round < solveRounds; round++ {
		mid := (a + b) / 2
		if sum(mid) < target {
			a = mid
		} else {
			b = mid
		}
	}
	t := (a + b) / 2
	for i := range e.Items {
		e.Items[i].setKcal(min(hi[i], max(lo[i], k[i]*math.Exp(t*dir[i]/umax))))
	}
}

func (it Item) ranges() (gLo, gHi, pLo, pHi float64) {
	if it.Locked() {
		return it.Grams.Mid, it.Grams.Mid, it.Per100Lo * math.Exp(-it.LowSlack), it.Per100Hi * math.Exp(it.HighSlack)
	}
	return it.Grams.Low * math.Exp(-it.LowSlack/2), it.Grams.High * math.Exp(it.HighSlack/2),
		it.Per100Lo * math.Exp(-it.LowSlack/2), it.Per100Hi * math.Exp(it.HighSlack/2)
}

func (it Item) kcalRange() (float64, float64) {
	gLo, gHi, pLo, pHi := it.ranges()
	return gLo * pLo / 100, gHi * pHi / 100
}

func (it Item) gramsShare() float64 {
	if it.Locked() {
		return 0
	}
	g := it.Grams.Sigma * it.Grams.Sigma
	p := it.Per100Sigma * it.Per100Sigma
	if g+p == 0 {
		return 0.5
	}
	return g / (g + p)
}

func (it *Item) setKcal(target float64) {
	k := it.Kcal()
	if k <= 0 || target <= 0 {
		return
	}
	lo, hi := it.kcalRange()
	target = min(hi, max(lo, target))
	gLo, gHi, pLo, pHi := it.ranges()
	g := it.Grams.Mid
	p := it.Per100[Kcal]
	gNew := g
	if !it.Locked() {
		gNew = min(gHi, max(gLo, g*math.Pow(target/k, it.gramsShare())))
	}
	pNew := target * 100 / gNew
	if pNew < pLo || pNew > pHi {
		pNew = min(pHi, max(pLo, pNew))
		if !it.Locked() {
			gNew = min(gHi, max(gLo, target*100/pNew))
		}
	}
	it.Grams.Mid = gNew
	it.Per100 = it.Per100.Scale(pNew / p)
}

func (it *Item) SetGrams(grams float64) {
	grams = max(minGramsAfterSet, grams)
	it.Grams = NewInterval(grams, sigmaStated)
	it.Evidence = EvidenceStated
	it.Basis = fmt.Sprintf("%s г, указано", number(grams))
	if it.Told != nil {
		told := *it.Told
		told.Amount, told.Grams, told.Count = "", grams, 0
		it.Told = &told
	}
}

func (it *Item) Shift(f float64) {
	a := it.gramsShare()
	gk, pk := math.Pow(f, a), math.Pow(f, 1-a)
	it.Grams.Low, it.Grams.Mid, it.Grams.High = it.Grams.Low*gk, it.Grams.Mid*gk, it.Grams.High*gk
	it.Per100 = it.Per100.Scale(pk)
	it.Per100Lo, it.Per100Hi = it.Per100Lo*pk, it.Per100Hi*pk
}

func (e *Estimate) judged(name string) bool {
	judged := false
	for _, s := range e.History {
		switch s.Verdict {
		case VerdictReread:
			judged = judged && s.Item != name
		case VerdictItem, VerdictEdit:
			judged = judged || s.Item == name
		default:
			judged = true
		}
	}
	return judged
}

func (e *Estimate) Contributions(at time.Time) []Contribution {
	var out []Contribution
	for _, it := range e.Items {
		if !it.Taught() || !e.judged(it.Name) || it.BaseKcal <= 0 || it.Kcal() <= 0 {
			continue
		}
		w := 1.0
		if e.Closed || it.Sure {
			w = closedWeight
		}
		out = append(out, Contribution{Dish: it.Dish, Group: it.Group, R: math.Log(it.Kcal() / it.BaseKcal), W: w, At: at})
	}
	return out
}

func (e *Estimate) Names() string {
	names := make([]string, 0, len(e.Items))
	for _, it := range e.Items[:min(len(e.Items), 3)] {
		names = append(names, it.Name)
	}
	return strings.Join(names, ", ")
}
