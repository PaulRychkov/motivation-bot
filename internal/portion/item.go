package portion

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type Evidence string

const (
	EvidenceStated Evidence = "stated"
	EvidenceCount  Evidence = "count"
	EvidencePhoto  Evidence = "photo"
	EvidenceLast   Evidence = "last"
	EvidenceUsual  Evidence = "usual"
	EvidenceGuess  Evidence = "guess"
)

const (
	sigmaStated = 0.03
	sigmaCount  = 0.12
	sigmaLast   = 0.15
	sigmaGuess  = 0.45
	sigmaTable  = 0.08
	sigmaMatch  = 0.20
	sigmaGroup  = 0.35
)

func (e Evidence) Stated() bool { return e == EvidenceStated }

type Interval struct {
	Low   float64
	Mid   float64
	High  float64
	Sigma float64
}

func NewInterval(mid, sigma float64) Interval {
	return Interval{Low: mid * math.Exp(-intervalZ*sigma), Mid: mid, High: mid * math.Exp(intervalZ*sigma), Sigma: sigma}
}

type Item struct {
	Name          string
	Dish          string
	Group         Group
	State         State
	Processing    Processing
	Evidence      Evidence
	FirstEvidence Evidence
	Grams         Interval
	Per100        Nutrients
	Per100Sigma   float64
	Per100Lo      float64
	Per100Hi      float64
	Basis         string
	FoodID        string
	FoodName      string
	Flags         []string
	Approx        bool
	Factor        float64
	BaseKcal      float64
	LowSlack      float64
	HighSlack     float64
	Sure          bool
	Pieces        float64
	Origin        string
	Scale         float64
	Generic       string
	Told          *Line     `json:",omitempty"`
	Table         Nutrients `json:"-"`
}

func (i Item) portionScale() float64 {
	if i.Scale > 0 {
		return i.Scale
	}
	return 1
}

func (i Item) Kcal() float64 { return i.Grams.Mid / 100 * i.Per100[Kcal] }

func (i Item) Nutrients() Nutrients { return i.Per100.Scale(i.Grams.Mid / 100) }

func (i Item) Locked() bool { return i.Evidence.Stated() }

func (i Item) Variance() float64 {
	g := i.Grams.Sigma
	if i.Locked() {
		g = 0
	}
	return g*g + i.Per100Sigma*i.Per100Sigma
}

func (i Item) WeighedAs(before Item) Item {
	i.Grams, i.Evidence, i.Basis, i.Pieces, i.Scale = before.Grams, before.Evidence, before.Basis, before.Pieces, before.Scale
	return i
}

func (i Item) Words() string {
	if i.Told == nil {
		return ""
	}
	return i.Told.Amount
}

func (i Item) Marked() string {
	source, labelled := strings.CutPrefix(i.Origin, originLabel)
	switch {
	case i.Told != nil && strings.TrimSpace(i.Told.Brand) != "":
		return strings.TrimSpace(i.Told.Brand)
	case labelled:
		return source
	}
	return ""
}

func (i Item) Corrected() float64 {
	if i.Locked() || i.Evidence == EvidenceLast || i.BaseKcal <= 0 || i.Kcal() <= 0 {
		return 1
	}
	return i.Kcal() / i.BaseKcal
}

func (i Item) Taught() bool { return !i.FirstEvidence.Stated() }

type Totals struct {
	Kcal, Protein, Fat, Carbs, Fiber float64
}

func Sum(items []Item) Totals {
	var t Totals
	for _, it := range items {
		n := it.Nutrients()
		t.Kcal += n[Kcal]
		t.Protein += n[Protein]
		t.Fat += n[Fat]
		t.Carbs += n[Carbs]
		t.Fiber += n[Fiber]
	}
	return t
}

func DishKey(t *Tables, name string) string {
	tokens := dropStop(t.ReadSizes(words(name)).Remain)
	var kept []string
	for _, tok := range tokens {
		if len([]rune(tok)) < 3 || tok[0] >= '0' && tok[0] <= '9' {
			continue
		}
		kept = append(kept, stem(tok))
	}
	sort.Strings(kept)
	return strings.Join(kept, " ")
}

func (t Totals) Answer() string {
	return fmt.Sprintf("%.0f ккал · Б %.0f · Ж %.0f · У %.0f", t.Kcal, t.Protein, t.Fat, t.Carbs)
}

func ItemFromTotals(t *Tables, name string, grams float64, n Nutrients) Item {
	per100 := n.Scale(100 / max(grams, minGramsAfterSet))
	group := OtherFood
	info, _ := t.Group(group)
	it := Item{
		Name: name, Dish: DishKey(t, name), Group: group, Evidence: EvidenceUsual, FirstEvidence: EvidenceUsual,
		Grams: NewInterval(grams, sigmaGuess), Per100: per100, Per100Sigma: sigmaMatch, Factor: 1,
	}
	it.Per100Lo = max(info.KcalPerGram[0]*100, per100[Kcal]*math.Exp(-intervalZ*sigmaMatch))
	it.Per100Hi = min(info.KcalPerGram[1]*100, per100[Kcal]*math.Exp(intervalZ*sigmaMatch))
	if it.Per100Lo > it.Per100Hi {
		it.Per100Lo, it.Per100Hi = per100[Kcal]*math.Exp(-intervalZ*sigmaMatch), per100[Kcal]*math.Exp(intervalZ*sigmaMatch)
	}
	it.BaseKcal = it.Kcal()
	return it
}
