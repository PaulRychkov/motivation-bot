package portion

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

const (
	liquidLeft      = "liquid left"
	liquidEnergy    = 0.93
	nutrientFigure  = `(\d+(?:[.,]\d+)?)\s*(?:г|гр|грамм\p{L}*)?\.?\s*(?:чист\p{L}+\s+)?`
	leftLiquidWords = `(?:соус|бульон|юшк|подлив|жидкост)\p{L}*`
)

var statedNutrients = []struct {
	key     string
	word    string
	pattern *regexp.Regexp
}{
	{Protein, "белка", regexp.MustCompile(nutrientFigure + `(?:белка|белков|белок|протеина\s+чистого)(?:$|[^\p{L}])`)},
	{Fat, "жиров", regexp.MustCompile(nutrientFigure + `(?:жира|жиров)(?:$|[^\p{L}])`)},
	{Carbs, "углеводов", regexp.MustCompile(nutrientFigure + `(?:углевода|углеводов)(?:$|[^\p{L}])`)},
}

var (
	liquidPattern  = regexp.MustCompile(`(?:^|[^\p{L}])` + leftLiquidWords)
	leftPattern    = regexp.MustCompile(`(?:^|[^\p{L}])(?:не\s+(?:\p{L}+\s+)?(?:(?:вы|до)?пи[лт]\p{L}*|(?:до|съ)ел\p{L}*|(?:съ|до)еден\p{L}*)|(?:вы|до)?пи[лт]\p{L}*\s+не|(?:недо|остав|остал)\p{L}*|вычесть|вычти|вычита\p{L}*|минус)(?:$|[^\p{L}])`)
	partialPattern = regexp.MustCompile(`(?:^|[^\p{L}])(?:част\p{L}*|половин\p{L}*|немно\p{L}*|чуть|остат\p{L}*)`)
)

type StatedNutrient struct {
	Key   string
	Word  string
	Grams float64
}

func cutNutrient(text string) (StatedNutrient, string) {
	for _, n := range statedNutrients {
		if v, rest := cutNumber(text, n.pattern); v > 0 {
			return StatedNutrient{Key: n.key, Word: n.word, Grams: v}, rest
		}
	}
	return StatedNutrient{}, text
}

func leftLiquid(text string) (ModifierRow, bool) {
	lower := strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	if !liquidPattern.MatchString(lower) || !leftPattern.MatchString(lower) {
		return ModifierRow{}, false
	}
	energy := liquidEnergy
	if partialPattern.MatchString(lower) {
		energy = (whole + liquidEnergy) / 2
	}
	return ModifierRow{Kind: liquidLeft, FatFactor: whole, SugarFactor: whole, Energy: energy}, true
}

func (r *reading) readLeftLiquid() {
	left, ok := leftLiquid(strings.Join(append([]string{r.line.Amount, r.line.Name}, r.line.Flags...), " , "))
	if !ok {
		return
	}
	r.mods = append(slices.DeleteFunc(r.mods, func(m ModifierRow) bool { return m.Energy < whole }), left)
	r.left = whole - left.Energy
}

func (r reading) byNutrient(item *Item) (float64, string, bool) {
	stated := r.amount.Nutrient
	have := item.Per100[stated.Key]
	if stated.Grams <= 0 || have <= 0 {
		return 0, "", false
	}
	return stated.Grams / have * 100, fmt.Sprintf("%s г %s", number(stated.Grams), stated.Word), true
}

const (
	macrosMost     = 105.0
	kcalMost       = 905.0
	kcalPerFiber   = 2.0
	energyApart    = 0.4
	energyApartMin = 60.0
	proteinDayMost = 300.0
	kcalDayMost    = 7000.0
	unsaidMost     = 4.0
	dryPowderMost  = 150.0
)

func Impossible(t *Tables, items []Item) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	for _, it := range items {
		n := it.Per100
		if it.namedByHim() {
			continue
		}
		if sum := n[Protein] + n[Fat] + n[Carbs]; sum > macrosMost {
			add("%s: в 100 г выходит %.0f г белков, жиров и углеводов", it.Name, sum)
		}
		if n[Kcal] > kcalMost {
			add("%s: %.0f ккал на 100 г, больше, чем в чистом жире", it.Name, n[Kcal])
		}
		if it.Appraised() {
			continue
		}
		if atwater := n.AtwaterKcal() + kcalPerFiber*n[Fiber]; n[alcoholKey] == 0 && atwater > 0 && it.Origin != originSaid && math.Abs(n[Kcal]-atwater) > max(energyApartMin, energyApart*max(n[Kcal], atwater)) {
			add("%s: калории (%.0f) не сходятся с БЖУ (%.0f) на 100 г", it.Name, n[Kcal], atwater)
		}
		if it.Evidence.Stated() {
			continue
		}
		if usual, ok := t.GroupPortion(it.Group); ok && it.Pieces <= whole && it.Grams.Mid > unsaidMost*usual.High {
			add("%s: %.0f г, а веса Павел не называл", it.Name, it.Grams.Mid)
		}
	}
	for _, it := range items {
		if row, powder := t.powderOf(it.Name, ""); powder && !it.Appraised() && row.Form == formDry && strings.Contains(it.Origin, row.NameRU) && it.Grams.Mid > dryPowderMost {
			add("%s: %.0f г сухого порошка за раз", it.Name, it.Grams.Mid)
		}
	}
	total := Sum(items)
	if total.Protein > proteinDayMost {
		add("всего %.0f г белка за день: столько не съесть", total.Protein)
	}
	if total.Kcal > kcalDayMost {
		add("всего %.0f ккал за день: столько не съесть", total.Kcal)
	}
	return out
}
