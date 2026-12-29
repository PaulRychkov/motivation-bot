package brand

import (
	"math"
	"strings"
)

const (
	portionColumnBytes = 700
	portionScaleLeast  = 1.15
	portionTolerance   = 0.06
	printedRounding    = 0.06
	portionMacrosLeast = 2
)

func namesBase(c claim) bool {
	return c.PerGrams.Set || strings.Contains(string(c.Quote), "100")
}

func nearly(printed, expected, slack float64) bool {
	return math.Abs(printed-expected) <= max(portionTolerance*expected, slack)
}

func hundredColumn(numbers []foundNumber, p printedFigures) (printedFigures, bool) {
	if p.Base != baseGramsDefault || p.Kcal <= 0 {
		return printedFigures{}, false
	}
	for i, n := range numbers {
		scale := n.value / p.Kcal
		if scale < portionScaleLeast || n.value > kcalPer100AtMost {
			continue
		}
		if whole, ok := columnAt(numbers, i, p, scale); ok {
			return whole, true
		}
	}
	return printedFigures{}, false
}

func columnAt(numbers []foundNumber, anchor int, p printedFigures, scale float64) (printedFigures, bool) {
	whole := printedFigures{Kcal: numbers[anchor].value, Base: baseGramsDefault, Alcohol: p.Alcohol}
	at := numbers[anchor].at
	portion := baseGramsDefault / scale
	claims := macroClaims(p)
	var columns [3]float64
	kcalSeen, portionSeen := false, false
	for _, n := range numbers {
		if n.at < at-portionColumnBytes {
			continue
		}
		if n.at > at+portionColumnBytes {
			break
		}
		kcalSeen = kcalSeen || sameNumber(n.value, p.Kcal)
		portionSeen = portionSeen || nearly(n.value, portion, 0)
		for k, claimed := range claims {
			expected := claimed * scale
			if claimed > 0 && nearly(n.value, expected, printedRounding*scale) && math.Abs(n.value-expected) < math.Abs(columns[k]-expected) {
				columns[k] = n.value
			}
		}
	}
	matched := 0
	for _, value := range columns {
		if value > 0 {
			matched++
		}
	}
	whole.Protein, whole.Fat, whole.Carbs = columns[0], columns[1], columns[2]
	return whole, kcalSeen && portionSeen && matched >= portionMacrosLeast && plausible(whole.nutrition())
}

func (p printedFigures) nutrition() nutrition {
	return nutrition{Kcal: p.Kcal, Protein: p.Protein, Fat: p.Fat, Carbs: p.Carbs, Alcohol: p.Alcohol}
}
