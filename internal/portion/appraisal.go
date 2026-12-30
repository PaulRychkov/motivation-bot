package portion

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

const (
	originAppraised = "источник: "
	weighedByWords  = "вес из твоих слов"
	borrowedLeast   = 0.25
	borrowedMost    = 4.0
	gramsPerHundred = 100.0
	saturatedKey    = "saturated"
)

var (
	fatParts  = []string{saturatedKey, "trans", "cholesterol", "omega3", "epa_dha"}
	carbParts = []string{Sugar, AddedSugar}
)

type Appraisal struct {
	Grams   float64  `json:"grams"`
	Low     float64  `json:"low,omitempty"`
	High    float64  `json:"high,omitempty"`
	Kcal    float64  `json:"kcal"`
	Protein float64  `json:"protein"`
	Fat     float64  `json:"fat"`
	Carbs   float64  `json:"carbs"`
	Fiber   float64  `json:"fiber,omitempty"`
	Alcohol float64  `json:"alcohol,omitempty"`
	Why     string   `json:"why,omitempty"`
	Source  string   `json:"source,omitempty"`
	Weighed bool     `json:"weighed,omitempty"`
	Named   []string `json:"named,omitempty"`

	WeightFrom string  `json:"weight_from,omitempty"`
	WholeOne   float64 `json:"whole_one,omitempty"`
	FoodFrom   string  `json:"food_from,omitempty"`
}

func (a *Appraisal) usable() bool { return a != nil && a.Grams > 0 }

func (a Appraisal) macros() Nutrients {
	out := Nutrients{Kcal: a.Kcal, Protein: a.Protein, Fat: a.Fat, Carbs: a.Carbs, Fiber: a.Fiber}
	if a.Alcohol > 0 {
		out[Alcohol] = a.Alcohol
	}
	return out
}

func (a Appraisal) interval() Interval {
	if a.Weighed {
		return NewInterval(a.Grams, sigmaStated)
	}
	usual := NewInterval(a.Grams, sigmaGroup)
	low, high := a.Low, a.High
	if low <= 0 || low > a.Grams {
		low = usual.Low
	}
	if high < a.Grams {
		high = usual.High
	}
	return rangedInterval(a.Grams, low, high)
}

func (a Appraisal) basis() string {
	why := strings.TrimSpace(a.Why)
	if a.WeightFrom != "" || a.FoodFrom != "" {
		food := a.FoodFrom
		if food != "" && a.Kcal > 0 {
			food += ", " + number(math.Round(a.Kcal)) + " ккал на 100 г"
		}
		parts := []string{"вес: " + a.WeightFrom, "состав: " + food, why}
		return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" || strings.HasSuffix(part, ": ") }), "; ")
	}
	if !a.Weighed {
		return why
	}
	said := fmt.Sprintf("%s г, %s", number(a.Grams), weighedByWords)
	if why != "" {
		said += "; " + why
	}
	return said
}

func borrowedMicros(table, macros Nutrients) Nutrients {
	share := func(key string) float64 {
		if table[key] <= 0 {
			return whole
		}
		return min(borrowedMost, max(borrowedLeast, macros[key]/table[key]))
	}
	out, byFat, byCarbs := table.Scale(share(Kcal)), table.Scale(share(Fat)), table.Scale(share(Carbs))
	for _, key := range fatParts {
		if v, ok := byFat[key]; ok {
			out[key] = v
		}
	}
	for _, key := range carbParts {
		if v, ok := byCarbs[key]; ok {
			out[key] = min(v, macros[Carbs])
		}
	}
	if v, ok := out[saturatedKey]; ok {
		out[saturatedKey] = min(v, macros[Fat])
	}
	if v, ok := table[waterKey]; ok {
		out[waterKey] = min(v, max(0, gramsPerHundred-macros[Protein]-macros[Fat]-macros[Carbs]-macros[Alcohol]))
	}
	if v, ok := out[Alcohol]; ok {
		out[Alcohol] = min(v, max(0, macros[Kcal]-macros.AtwaterKcal())/kcalPerAlcohol)
	}
	maps.Copy(out, macros)
	return out
}

func (i *Item) appraise(a Appraisal) {
	i.Evidence = EvidenceAppraised
	if a.Weighed {
		i.Evidence = EvidenceStated
	}
	i.Grams, i.Basis = a.interval(), a.basis()
	i.Per100, i.Per100Sigma = borrowedMicros(i.Per100, a.macros()), sigmaMatch
	i.Per100Lo, i.Per100Hi = a.Kcal*math.Exp(-intervalZ*sigmaMatch), a.Kcal*math.Exp(intervalZ*sigmaMatch)
	i.Approx, i.Pieces, i.Scale, i.Origin = false, 0, 0, ""
	if source := strings.TrimSpace(a.Source); source != "" && !strings.Contains(i.Basis, source) {
		i.Origin = originAppraised + source
	}
}

func (i Item) namedByHim() bool { return i.Appraised() && len(i.Told.Appraisal.Named) > 0 }

func (i Item) Appraised() bool { return i.Told != nil && i.Told.Appraisal.usable() }
