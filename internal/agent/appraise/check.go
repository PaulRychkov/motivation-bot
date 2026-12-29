package appraise

import (
	"fmt"
	"math"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	kcalPerProtein = 4.0
	kcalPerFat     = 9.0
	kcalPerCarbs   = 4.0
	kcalPerFiber   = 2.0
	kcalPerAlcohol = 7.0
	macrosMost     = 102.0
	kcalMost       = 902.0
	energyApart    = 0.15
	energyApartMin = 20.0
	productApart   = 0.08
	weightApart    = 0.03
	nutrientApart  = 0.12
	volumeApart    = 0.05
	statedKcalLow  = 0.6
	statedKcalHigh = 1.1
	movedLeast     = 0.07
	movedByCode    = 0.12
	dayKcalMost    = 7000.0
	spreadUnknown  = 0.2
	spreadEaten    = 0.1
)

func (p Portion) energy() float64 {
	return kcalPerProtein*p.Protein + kcalPerFat*p.Fat + kcalPerCarbs*p.Carbs + kcalPerFiber*max(0, p.Fiber-p.Carbs) + kcalPerAlcohol*p.Alcohol
}

func (p Portion) of(nutrient string) float64 {
	switch nutrient {
	case portion.Protein:
		return p.Protein
	case portion.Fat:
		return p.Fat
	case portion.Carbs:
		return p.Carbs
	}
	return 0
}

func apart(got, want, share float64) bool { return math.Abs(got-want) > share*math.Abs(want) }

func (a answered) faults(r Row) []string {
	if r.Part != nil {
		return r.Part.faults(a.Part, r.Want)
	}
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	p := a.portion()
	if p.Grams <= 0 {
		add("нет веса")
		return out
	}
	if a.Kcal > 0 && apart(a.Kcal, p.total(), productApart) && math.Abs(a.Kcal-p.total()) > energyApartMin/2 {
		add("%.0f г по %.0f ккал на 100 г — это %.0f ккал, а в kcal стоит %.0f", p.Grams, p.Kcal, p.total(), a.Kcal)
	}
	out = append(out, Impossible(p.Appraisal)...)
	out = append(out, r.Told.faults(p)...)
	if r.tooHeavy(p) {
		add("веса одной штуки нигде не напечатано, а в строке %.0f г: столько такие штуки не весят, это вес упаковки или порции из нескольких", p.Grams)
	}
	if r.Low > 0 && r.High > 0 && (p.Grams < r.Low || p.Grams > r.High) {
		add("вес %.0f г, а по фото от %.0f до %.0f г", p.Grams, r.Low, r.High)
	}
	if r.Was != nil && !moved(p.total(), r.Was.Kcal, r.Want) {
		add("было %.0f ккал, он сказал, что %s, а стало %.0f", r.Was.Kcal, directionWords[r.Want], p.total())
	}
	return out
}

func (r Row) tooHeavy(p Portion) bool { return r.Most > 0 && !p.Weighed && p.Grams > r.Most }

func Impossible(a models.Appraisal) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if sum := a.Protein + a.Fat + a.Carbs + a.Alcohol; sum > macrosMost {
		add("в 100 г выходит %.0f г белков, жиров, углеводов и спирта", sum)
	}
	if a.Kcal > kcalMost {
		add("%.0f ккал на 100 г — больше, чем в чистом жире", a.Kcal)
	}
	if energy := (Portion{Appraisal: a}).energy(); energy > 0 && math.Abs(a.Kcal-energy) > max(energyApartMin, energyApart*max(a.Kcal, energy)) {
		add("калории на 100 г (%.0f) не сходятся с БЖУ и спиртом (%.0f). Напиток со спиртом — впиши alcohol100 (крепость × 0,79) и калории под БЖУ не занижай; без спирта — исправь калории или состав", a.Kcal, energy)
	}
	return out
}

func (t Told) faults(p Portion) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if !t.Partial && t.Grams > 0 && apart(p.Grams, t.Grams, weightApart) {
		add("он сам назвал вес: %.0f г, а в строке %.0f", t.Grams, p.Grams)
	}
	if !t.Partial && t.Grams == 0 && t.ML > 0 && apart(p.Grams, t.Poured, volumeApart) {
		add("он сам назвал объём: %.0f мл, это %.0f г, а в строке %.0f", t.ML, t.Poured, p.Grams)
	}
	if t.Kcal100 > 0 && apart(p.Kcal, t.Kcal100, productApart) {
		add("он сам назвал %.0f ккал на 100 г, а в строке %.0f", t.Kcal100, p.Kcal)
	}
	if t.Kcal > 0 && (p.total() < t.Kcal*statedKcalLow || p.total() > t.Kcal*statedKcalHigh) {
		add("он сам назвал %.0f ккал, а в строке %.0f", t.Kcal, p.total())
	}
	for _, n := range t.Named {
		if got := p.of(n.Key) * p.Grams / 100; n.Grams <= p.Grams && apart(got, n.Grams, nutrientApart) {
			add("он сам назвал %.0f г %s, а в строке %.0f", n.Grams, n.Word, got)
		}
	}
	return out
}

func moved(now, before float64, want Direction) bool {
	switch want {
	case Lower:
		return now <= before*(1-movedLeast)
	case Higher:
		return now >= before*(1+movedLeast)
	}
	return true
}

func (p Portion) energised(kcal float64) Portion {
	if p.Kcal > 0 && kcal > 0 {
		k := kcal / p.Kcal
		p.Kcal, p.Protein, p.Fat, p.Carbs, p.Fiber, p.Alcohol = kcal, p.Protein*k, p.Fat*k, p.Carbs*k, p.Fiber*k, p.Alcohol*k
	}
	return p
}

func (p Portion) cooked(recipe models.Appraisal) Portion {
	p.Kcal, p.Protein, p.Fat, p.Carbs, p.Fiber, p.Alcohol = recipe.Kcal, recipe.Protein, recipe.Fat, recipe.Carbs, recipe.Fiber, recipe.Alcohol
	return p
}

func (p Portion) weighing(grams float64) Portion {
	if p.Grams > 0 && grams > 0 {
		k := grams / p.Grams
		p.Grams, p.Low, p.High = grams, p.Low*k, p.High*k
	}
	return p
}

func (p Portion) reaching(kcal float64) Portion {
	if total := p.total(); total > 0 && !p.Weighed {
		return p.weighing(p.Grams * kcal / total)
	}
	return p.energised(kcal * 100 / p.Grams)
}

func (a answered) settled(r Row) Portion {
	if r.Part != nil {
		return r.Part.applied(a.Part).limited()
	}
	p := a.portion()
	if byTotal := a.Kcal * 100 / p.Grams; a.Kcal > 0 && p.energy() > 0 && math.Abs(byTotal-p.energy()) < math.Abs(p.Kcal-p.energy()) {
		p.Kcal = byTotal
	}
	if sum := p.Protein + p.Fat + p.Carbs + p.Alcohol; sum > macrosMost {
		k := macrosMost / sum
		p.Protein, p.Fat, p.Carbs, p.Alcohol = p.Protein*k, p.Fat*k, p.Carbs*k, p.Alcohol*k
	}
	if p.Kcal > kcalMost || p.Kcal <= 0 {
		p.Kcal = min(kcalMost, p.energy())
	}
	if p.Alcohol > 0 {
		p.Kcal = min(kcalMost, max(p.Kcal, p.energy()))
	}
	if r.Recipe != nil {
		p = p.cooked(*r.Recipe)
	}
	p = r.Told.kept(p, r.weighedByNutrient())
	if r.tooHeavy(p) {
		p = p.weighing(r.Most)
	}
	if r.Low > 0 && r.High > 0 && !p.Weighed {
		p.Grams = min(r.High, max(r.Low, p.Grams))
		p.Low, p.High = r.Low, r.High
	}
	if r.Was != nil && !moved(p.total(), r.Was.Kcal, r.Want) {
		p = p.reaching(r.Was.Kcal * shifted(r.Want))
	}
	return p.limited()
}

func shifted(want Direction) float64 {
	if want == Lower {
		return 1 - movedByCode
	}
	return 1 + movedByCode
}

func (t Told) kept(p Portion, byNutrient bool) Portion {
	if t.Kcal100 > 0 && apart(p.Kcal, t.Kcal100, productApart) {
		p = p.energised(t.Kcal100)
	}
	switch {
	case t.Grams > 0:
		p.Grams, p.Weighed = t.Grams, true
	case t.ML > 0:
		p.Grams, p.Weighed = t.Poured, true
	case byNutrient && len(t.Named) > 0:
		if inside := p.of(t.Named[0].Key); inside > 0 {
			p = p.weighing(t.Named[0].Grams / inside * 100)
		}
	}
	if t.Partial && p.Weighed && p.Eaten > 0 && p.Eaten < 1 {
		whole := p.Grams
		p.Grams, p.Weighed = whole*p.Eaten, false
		p.Low, p.High = p.Grams*(1-spreadEaten), min(whole, p.Grams*(1+spreadEaten))
	}
	if t.Kcal > 0 && (p.total() < t.Kcal*statedKcalLow || p.total() > t.Kcal*statedKcalHigh) {
		p = p.reaching(t.Kcal)
	}
	if p.Weighed {
		p.Low, p.High = p.Grams, p.Grams
	}
	return p
}

func (p Portion) limited() Portion {
	if p.Weighed {
		return p
	}
	if p.Low <= 0 || p.Low > p.Grams {
		p.Low = p.Grams * (1 - spreadUnknown)
	}
	if p.High < p.Grams {
		p.High = p.Grams * (1 + spreadUnknown)
	}
	return p
}
