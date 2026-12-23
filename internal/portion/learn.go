package portion

import (
	"math"
	"time"
)

const (
	factorLeast     = 0.4
	factorMost      = 2.0
	halfLifeDays    = 60.0
	shrinkAll       = 0.5
	shrinkGroup     = 1.0
	shrinkDish      = 0.5
	hoursPerDay     = 24.0
	ScopeAll        = "all"
	ScopeGroup      = "group"
	ScopeDish       = "dish"
	allKey          = "all"
	minWeightToKeep = 1e-6
	dishesInGroup   = 2
)

type Contribution struct {
	Dish  string
	Group Group
	R     float64
	W     float64
	At    time.Time
}

type Factor struct {
	Log    float64   `json:"log"`
	Weight float64   `json:"weight"`
	At     time.Time `json:"at"`
}

type FactorSet struct {
	All    Factor
	Groups map[Group]Factor
	Dishes map[string]Factor
}

func clipLog(v float64) float64 { return min(math.Log(factorMost), max(math.Log(factorLeast), v)) }

func (f FactorSet) For(dish string, group Group) float64 {
	total := f.All.Log + f.Groups[group].Log + f.Dishes[dish].Log
	return math.Exp(clipLog(total))
}

func decay(c Contribution, now time.Time) float64 {
	age := now.Sub(c.At).Hours() / hoursPerDay
	if age < 0 {
		age = 0
	}
	return c.W * math.Pow(0.5, age/halfLifeDays)
}

type accum struct {
	sum, weight float64
	at          time.Time
}

func (a *accum) add(r, w float64, at time.Time) {
	a.sum += w * r
	a.weight += w
	if at.After(a.at) {
		a.at = at
	}
}

func (a accum) factor(shrink float64) Factor {
	if a.weight < minWeightToKeep {
		return Factor{}
	}
	return Factor{Log: clipLog(a.sum / (a.weight + shrink)), Weight: a.weight, At: a.at}
}

func FitFactors(list []Contribution, now time.Time) FactorSet {
	var all accum
	for _, c := range list {
		all.add(c.R, decay(c, now), c.At)
	}
	set := FactorSet{All: all.factor(shrinkAll), Groups: map[Group]Factor{}, Dishes: map[string]Factor{}}
	groups, kinds := map[Group]*accum{}, map[Group]map[string]bool{}
	for _, c := range list {
		a := groups[c.Group]
		if a == nil {
			a = &accum{}
			groups[c.Group], kinds[c.Group] = a, map[string]bool{}
		}
		kinds[c.Group][c.Dish] = true
		a.add(c.R-set.All.Log, decay(c, now), c.At)
	}
	for g, a := range groups {
		if len(kinds[g]) < dishesInGroup {
			continue
		}
		set.Groups[g] = a.factor(shrinkGroup)
	}
	dishes := map[string]*accum{}
	for _, c := range list {
		if c.Dish == "" {
			continue
		}
		a := dishes[c.Dish]
		if a == nil {
			a = &accum{}
			dishes[c.Dish] = a
		}
		a.add(c.R-set.All.Log-set.Groups[c.Group].Log, decay(c, now), c.At)
	}
	for d, a := range dishes {
		set.Dishes[d] = a.factor(shrinkDish)
	}
	return set
}
