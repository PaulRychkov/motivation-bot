package foodbench

import (
	"math"

	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	rangeBelow = 0.7
	rangeAbove = 1.4
)

func armLines(result portion.PhotoResult, arm string) ([]portion.Line, bool) {
	var lines []portion.Line
	for _, meal := range result.Meals {
		for _, it := range meal.Items {
			line := it.Line()
			if it.Added || arm == ArmFused {
				lines = append(lines, line)
				continue
			}
			r := it.Direct
			if arm == ArmVolume {
				r = it.Volume
			}
			if r.Likely <= 0 {
				return nil, false
			}
			line.Grams, line.Amount = 0, ""
			line.Guess, line.GuessLow, line.GuessHigh = r.Likely, r.Low, r.High
			if line.GuessLow <= 0 {
				line.GuessLow = r.Likely * rangeBelow
			}
			if line.GuessHigh <= 0 {
				line.GuessHigh = r.Likely * rangeAbove
			}
			lines = append(lines, line)
		}
	}
	return lines, len(lines) > 0
}

type picker func(it portion.Item) float64

func massOf(it portion.Item) float64 { return it.Grams.Mid }

func nutrientOf(key string) picker {
	return func(it portion.Item) float64 { return it.Nutrients()[key] }
}

func spread(items []portion.Item, pick picker) Value {
	var total, below, above float64
	for _, it := range items {
		v := pick(it)
		total += v
		if it.Grams.Mid <= 0 {
			continue
		}
		below += math.Pow(v*(1-it.Grams.Low/it.Grams.Mid), 2)
		above += math.Pow(v*(it.Grams.High/it.Grams.Mid-1), 2)
	}
	return Value{Mid: total, Low: max(0, total-math.Sqrt(below)), High: total + math.Sqrt(above)}
}

func measure(items []portion.Item) Measures {
	return Measures{
		Mass:    spread(items, massOf),
		Kcal:    spread(items, nutrientOf(portion.Kcal)),
		Protein: spread(items, nutrientOf(portion.Protein)),
		Fat:     spread(items, nutrientOf(portion.Fat)),
		Carbs:   spread(items, nutrientOf(portion.Carbs)),
	}
}
