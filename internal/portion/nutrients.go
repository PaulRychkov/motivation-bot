package portion

import "math"

const (
	Kcal    = "kcal"
	Protein = "protein"
	Fat     = "fat"
	Carbs   = "carbs"
	Fiber   = "fiber"
	Sugar   = "sugar"
	Alcohol = "alcohol"

	AddedSugar = "added_sugar"

	kcalPerProtein = 4.0
	kcalPerFat     = 9.0
	kcalPerCarbs   = 4.0
	kcalPerAlcohol = 7.0
	atwaterShare   = 0.2
	atwaterLeast   = 20.0
	roundTo        = 1000.0
)

type Nutrients map[string]float64

func (n Nutrients) Clone() Nutrients {
	out := make(Nutrients, len(n))
	for k, v := range n {
		out[k] = v
	}
	return out
}

func (n Nutrients) Scale(k float64) Nutrients {
	out := make(Nutrients, len(n))
	for key, v := range n {
		out[key] = math.Round(v*k*roundTo) / roundTo
	}
	return out
}

func (n Nutrients) Add(other Nutrients) {
	for k, v := range other {
		n[k] += v
	}
}

func (n Nutrients) Known() bool { return n[Kcal] > 0 }

func (n Nutrients) AtwaterKcal() float64 {
	return kcalPerProtein*n[Protein] + kcalPerFat*n[Fat] + kcalPerCarbs*n[Carbs] + kcalPerAlcohol*n[Alcohol]
}

func (n Nutrients) EnergyConsistent() bool {
	if !n.Known() {
		return false
	}
	if n[Protein] == 0 && n[Fat] == 0 && n[Carbs] == 0 {
		return true
	}
	return math.Abs(n[Kcal]-n.AtwaterKcal()) <= max(atwaterLeast, n[Kcal]*atwaterShare)
}
