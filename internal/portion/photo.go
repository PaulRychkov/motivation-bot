package portion

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	directSigmaLeast = 0.5
	directSigmaMost  = 0.75
	lowConfidence    = 0.5
	lowConfidenceAdd = 0.1
	lengthSigma      = 0.08
	lengthSigmaSure  = 0.05
	lengthSigmaBad   = 0.15
	volumeBaseSigma  = 0.12
	occludedSigma    = 0.3
	disagreeRatio    = 2.0
	armCorrelation   = 0.5
	pieceSigma       = 0.3
	capacityLeeway   = 1.1
	plausibleLow     = 0.25
	plausibleHigh    = 4.0
	referenceOffBy   = 0.1
	presenceLeast    = 0.5
	gramsRound       = 5.0
	gramsRoundAbove  = 50.0
)

const (
	sourcePack     = "вес на упаковке"
	sourcePiece    = "штучный вес"
	sourcePieceToo = "снимок и штучный вес"
	sourceBoth     = "объём с плотностью и оценка модели"
	sourceDisagree = "объём с плотностью и оценка модели расходятся больше чем вдвое"
	sourceDirect   = "оценка модели по снимку"
	sourceVolume   = "объём с плотностью"
	sourceClamped  = "обычный диапазон порций"
	sourceHidden   = "добавка, которой не видно"
	sourceDiff     = "до еды минус после еды"
	sourceUsual    = "обычная порция"
)

type PhotoItem struct {
	Name       string
	English    string
	Group      Group
	State      State
	Likely     float64
	Low        float64
	High       float64
	Stated     bool
	Piece      bool
	Count      float64
	Unit       string
	Flags      []string
	Source     string
	Direct     Range
	Volume     Range
	Disagree   bool
	Per100     Nutrients
	Confidence float64
	Doubt      string
	Photos     []Index
	Added      bool
	Occluded   float64
	View       string
	Role       string
	ID         string
}

type PhotoMeal struct {
	Items  []PhotoItem
	Photos []Index
	Eaten  bool
}

type PhotoResult struct {
	Food  bool
	Text  string
	Meals []PhotoMeal
	Notes []string
}

type photoEnv struct {
	vessels map[string]Vessel
	length  map[Index]float64
}

func (t *Tables) photoEnvOf(v Vision) photoEnv {
	env := photoEnv{vessels: map[string]Vessel{}, length: map[Index]float64{}}
	for _, ves := range v.Vessels {
		env.vessels[ves.ID] = ves
	}
	for _, r := range v.References {
		photo := max(r.Photo, 1)
		sigma := lengthSigma
		if r.SizeCM > 0 {
			if row, ok := t.ReferenceBounds(r.Kind, r.What, ""); ok {
				sigma = t.referenceSigma(r, row)
			}
		}
		if cur, ok := env.length[photo]; !ok || sigma < cur {
			env.length[photo] = sigma
		}
	}
	return env
}

func (t *Tables) referenceSigma(r Reference, row ReferenceRow) float64 {
	sizeMM := float64(r.SizeCM) * 10
	if row.Fixed() {
		off := math.Abs(math.Log(sizeMM / row.TypicalMM))
		if off > referenceOffBy {
			return lengthSigmaBad
		}
		return lengthSigmaSure
	}
	if sizeMM < row.MinMM*(1-referenceOffBy) || sizeMM > row.MaxMM*(1+referenceOffBy) {
		return lengthSigmaBad
	}
	return lengthSigma
}

func (e photoEnv) lengthSigma(photo Index) float64 {
	if s, ok := e.length[photo]; ok {
		return s
	}
	return lengthSigma
}

type estimate struct {
	mid   float64
	sigma float64
}

func (e estimate) low() float64  { return e.mid * math.Exp(-intervalZ*e.sigma) }
func (e estimate) high() float64 { return e.mid * math.Exp(intervalZ*e.sigma) }

func directEstimate(it SeenItem) (estimate, bool) {
	r := it.Grams
	if !r.Known() || r.Likely <= 0 {
		return estimate{}, false
	}
	sigma := directSigmaLeast
	if r.Low > 0 && r.High > r.Low {
		sigma = max(sigma, math.Log(r.High/r.Low)/(2*intervalZ))
	}
	if c := float64(it.Confidence); c > 0 && c < lowConfidence {
		sigma += lowConfidenceAdd
	}
	return estimate{mid: r.Likely, sigma: min(sigma, directSigmaMost)}, true
}

func (t *Tables) volumeEstimate(it SeenItem, env photoEnv, group Group, state State) (estimate, bool) {
	shape := ParseShape(it.Shape)
	if shape == ShapeNone {
		return estimate{}, false
	}
	vessel := env.vessels[it.Vessel]
	kind := ParseVessel(vessel.Kind)
	ml := shape.Volume(it.DimsCM, float64(it.Fill), kind)
	if ml <= 0 && shape == ShapeLiquid && vessel.CapacityML > 0 && vessel.FillFrac > 0 {
		ml = float64(vessel.CapacityML) * float64(vessel.FillFrac)
	}
	if ml <= 0 {
		return estimate{}, false
	}
	if it.Count > 1 && !shape.OneMass() {
		ml *= float64(it.Count)
	}
	if limit := float64(vessel.CapacityML); limit > 0 && (kind == VesselBowl || kind == VesselMug || kind == VesselGlass) {
		ml = min(ml, limit*capacityLeeway)
	}
	d := t.Density([]string{it.NameRU, it.NameEN}, group, state, shape.DensityKind())
	if d.GramsPerML <= 0 {
		return estimate{}, false
	}
	linear := 3 * env.lengthSigma(it.Photo)
	sigma := math.Sqrt(sq(shape.LogSigma()) + sq(d.LogSigma) + sq(linear) + sq(volumeBaseSigma) + sq(occludedSigma*float64(it.Occluded)))
	return estimate{mid: ml * d.GramsPerML, sigma: sigma}, true
}

func sq(x float64) float64 { return x * x }

func (e estimate) agrees(other estimate) bool {
	return math.Abs(math.Log(e.mid/other.mid)) <= math.Log(disagreeRatio)
}

func (e estimate) contradictedBy(seen []estimate) bool {
	return len(seen) > 0 && !slices.ContainsFunc(seen, e.agrees)
}

func fuse(a, b estimate) (estimate, float64, float64, bool) {
	va, vb, shared := sq(a.sigma), sq(b.sigma), armCorrelation*a.sigma*b.sigma
	wa := 0.5
	if den := va + vb - 2*shared; den > 0 {
		wa = min(max((vb-shared)/den, 0), 1)
	}
	wb := 1 - wa
	mid := math.Exp(wa*math.Log(a.mid) + wb*math.Log(b.mid))
	sigma := math.Sqrt(sq(wa)*va + sq(wb)*vb + 2*wa*wb*shared)
	if a.agrees(b) {
		out := estimate{mid: mid, sigma: sigma}
		return out, out.low(), out.high(), false
	}
	low, high := min(a.low(), b.low()), max(a.high(), b.high())
	low, high = min(low, mid), max(high, mid)
	sigma = max(sigma, math.Log(high/low)/(2*intervalZ))
	return estimate{mid: mid, sigma: sigma}, low, high, true
}

func (t *Tables) pieceWeight(it SeenItem) (float64, bool) {
	if it.Count <= 0 {
		return 0, false
	}
	unit := ParseUnit(it.CountUnit)
	query := contentWords(it.NameRU)
	if row, score := t.FindPiece(query, unit); score > 0 {
		return row.Grams, true
	}
	if grams, ok := t.UnitGrams([]string{it.NameRU}, unit); ok {
		return grams, true
	}
	return 0, false
}

func fatFlags(it SeenItem, group Group, state State) []string {
	fat := strings.ToLower(strings.TrimSpace(it.VisibleFat))
	switch {
	case group == ReadyDishes:
		return nil
	case state == StateDeepFried:
		return []string{"во фритюре"}
	case state == StateFried && (fat == "glossy" || fat == "pooled"):
		return []string{"на масле"}
	}
	return nil
}

func (t *Tables) reconcileItem(it SeenItem, env photoEnv, note PhotoNote) PhotoItem {
	group := t.ParseGroup(it.Group)
	state := ParseState(it.State)
	if group == OtherFood {
		if row, score := t.FindPortion(contentWords(it.NameRU), OtherFood); score > 0 {
			group = row.Group
		}
	}
	out := PhotoItem{
		Name: it.NameRU, English: it.NameEN, Group: group, State: state, Count: float64(it.Count), Flags: fatFlags(it, group, state),
		Confidence: float64(it.Confidence), Doubt: it.Doubt, Photos: []Index{it.Photo}, Occluded: float64(it.Occluded),
		View: note.View, Role: note.Role, ID: it.ID,
	}
	if it.Pack != nil && it.Pack.HasNutrition() {
		out.Per100 = packPer100(it.Pack)
	}
	var seen []estimate
	direct, hasDirect := directEstimate(it)
	if hasDirect {
		seen = append(seen, direct)
		out.Direct = Range{Low: it.Grams.Low, Likely: it.Grams.Likely, High: it.Grams.High}
	}
	volume, hasVolume := t.volumeEstimate(it, env, group, state)
	if hasVolume {
		seen = append(seen, volume)
		out.Volume = Range{Low: volume.low(), Likely: volume.mid, High: volume.high()}
	}
	if it.Pack != nil && it.Pack.NetGrams > 0 {
		out.Likely = float64(it.Pack.NetGrams) * max(1, float64(it.Count))
		out.Low, out.High, out.Stated, out.Source = out.Likely, out.Likely, true, sourcePack
		return out
	}
	var piece estimate
	if each, ok := t.pieceWeight(it); ok {
		if e := (estimate{mid: each * float64(it.Count), sigma: pieceSigma}); !e.contradictedBy(seen) {
			piece, out.Piece = e, true
		}
	}
	var fused estimate
	switch {
	case out.Piece && !hasDirect && !hasVolume:
		out.Likely, out.Low, out.High, out.Source = piece.mid, piece.low(), piece.high(), sourcePiece
		return out
	case hasDirect && hasVolume:
		var low, high float64
		fused, low, high, out.Disagree = fuse(direct, volume)
		out.Likely, out.Low, out.High = fused.mid, low, high
		out.Source = sourceBoth
		if out.Disagree {
			out.Source = sourceDisagree
		}
	case hasDirect:
		fused = direct
		out.Likely, out.Low, out.High, out.Source = fused.mid, fused.low(), fused.high(), sourceDirect
	case hasVolume:
		fused = volume
		out.Likely, out.Low, out.High, out.Source = fused.mid, fused.low(), fused.high(), sourceVolume
	default:
		out.Source = sourceUsual
		if it.Count > 0 {
			out.Unit = strings.TrimSpace(it.CountUnit)
		}
		return out
	}
	if out.Piece {
		withPiece := combineIndependent(fused, piece)
		out.Likely, out.Source = withPiece.mid, sourcePieceToo
		out.Low, out.High = withPiece.low(), withPiece.high()
		if out.Disagree {
			out.Low, out.High = min(out.Low, fused.low()), max(out.High, fused.high())
		}
	}
	corroborated := out.Piece || (hasDirect && hasVolume && !out.Disagree)
	t.clampPlausible(&out, group, corroborated)
	return out
}

func combineIndependent(a, b estimate) estimate {
	wa, wb := 1/sq(a.sigma), 1/sq(b.sigma)
	mid := math.Exp((wa*math.Log(a.mid) + wb*math.Log(b.mid)) / (wa + wb))
	return estimate{mid: mid, sigma: math.Sqrt(1 / (wa + wb))}
}

func (t *Tables) clampPlausible(p *PhotoItem, group Group, corroborated bool) {
	row, ok := t.GroupPortion(group)
	if !ok || row.Low <= 0 || row.High <= 0 {
		return
	}
	low, high := plausibleLow*row.Low, plausibleHigh*row.High
	switch {
	case p.Likely < low && !corroborated:
		p.Likely, p.Source = low, sourceClamped
	case p.Likely > high:
		p.Likely, p.Source = high, sourceClamped
	default:
		return
	}
	p.Low, p.High = min(p.Low, p.Likely), max(p.High, p.Likely)
}

func packPer100(p *Pack) Nutrients {
	n := Nutrients{Kcal: float64(p.Per100.Kcal), Protein: float64(p.Per100.Protein), Fat: float64(p.Per100.Fat), Carbs: float64(p.Per100.Carbs)}
	if p.Per100.Fiber > 0 {
		n[Fiber] = float64(p.Per100.Fiber)
	}
	if !n.EnergyConsistent() {
		return nil
	}
	return n
}

func roundGrams(x float64) float64 {
	if x >= gramsRoundAbove {
		return math.Round(x/gramsRound) * gramsRound
	}
	return math.Round(x)
}

func (p PhotoItem) Amount() string {
	if p.Count <= 0 {
		return ""
	}
	unit := p.Unit
	if unit == "" {
		unit = "шт"
	}
	return strconv.FormatFloat(p.Count, 'f', -1, 64) + " " + unit
}

func (p PhotoItem) Line() Line {
	line := Line{Name: p.Name, English: p.English, Group: string(p.Group), State: string(p.State), Flags: append([]string(nil), p.Flags...), Per100: p.Per100}
	switch {
	case p.Stated:
		line.Grams = roundGrams(p.Likely)
	case p.Likely > 0:
		line.Guess = roundGrams(p.Likely)
		line.GuessLow = min(roundGrams(p.Low), line.Guess)
		line.GuessHigh = max(roundGrams(p.High), line.Guess)
		if line.GuessLow <= 0 {
			line.GuessLow = 1
		}
	default:
		line.Amount = p.Amount()
	}
	return line
}

func (p PhotoItem) Describe() string {
	text := fmt.Sprintf("%s: %s", p.Name, p.Source)
	if p.Likely > 0 {
		text += fmt.Sprintf(", %s г (%s–%s)", number(roundGrams(p.Likely)), number(roundGrams(p.Low)), number(roundGrams(p.High)))
	}
	return text
}
