package foodbench

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
)

const (
	closeShare   = 0.2
	nearShare    = 0.3
	percent      = 100.0
	summaryWidth = 12
)

type Metric struct {
	Name  string
	Unit  string
	Value func(Measures) Value
	Truth func(Truth) float64
}

var Metrics = []Metric{
	{"масса", "г", func(m Measures) Value { return m.Mass }, func(t Truth) float64 { return t.Mass }},
	{"ккал", "", func(m Measures) Value { return m.Kcal }, func(t Truth) float64 { return t.Kcal }},
	{"белок", "г", func(m Measures) Value { return m.Protein }, func(t Truth) float64 { return t.Protein }},
	{"жир", "г", func(m Measures) Value { return m.Fat }, func(t Truth) float64 { return t.Fat }},
	{"углеводы", "г", func(m Measures) Value { return m.Carbs }, func(t Truth) float64 { return t.Carbs }},
}

type Stat struct {
	N           int
	MedianAbs   float64
	MeanAbs     float64
	MAPE        float64
	MedianRatio float64
	Bias        float64
	Within20    float64
	Within30    float64
	Inside      float64
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func Compute(rows []Row, arm string, m Metric) Stat {
	var abs, rel, ratio, logs []float64
	var withinClose, withinNear, inside int
	for _, row := range rows {
		measures, ok := row.Arms[arm]
		truth := m.Truth(row.Truth)
		if !ok || truth <= 0 {
			continue
		}
		v := m.Value(measures)
		abs = append(abs, math.Abs(v.Mid-truth))
		rel = append(rel, math.Abs(v.Mid-truth)/truth)
		ratio = append(ratio, v.Mid/truth)
		if v.Mid > 0 {
			logs = append(logs, math.Log(v.Mid/truth))
		}
		if math.Abs(v.Mid-truth)/truth <= closeShare {
			withinClose++
		}
		if math.Abs(v.Mid-truth)/truth <= nearShare {
			withinNear++
		}
		if truth >= v.Low && truth <= v.High {
			inside++
		}
	}
	n := len(abs)
	if n == 0 {
		return Stat{}
	}
	return Stat{
		N: n, MedianAbs: median(abs), MeanAbs: mean(abs), MAPE: mean(rel) * percent, MedianRatio: median(ratio), Bias: mean(logs),
		Within20: float64(withinClose) / float64(n) * percent, Within30: float64(withinNear) / float64(n) * percent, Inside: float64(inside) / float64(n) * percent,
	}
}

func Common(rows []Row) []Row {
	var out []Row
	for _, row := range rows {
		all := true
		for _, arm := range Arms {
			if _, ok := row.Arms[arm]; !ok {
				all = false
			}
		}
		if all {
			out = append(out, row)
		}
	}
	return out
}

func Print(w io.Writer, rows []Row) {
	done := make([]Row, 0, len(rows))
	failed := 0
	for _, row := range rows {
		if row.Done() {
			done = append(done, row)
		} else {
			failed++
		}
	}
	fmt.Fprintf(w, "\nИТОГ: блюд разобрано %d, не разобрано %d\n", len(done), failed)
	printArms(w, "по всем блюдам, где способ применим", done)
	common := Common(done)
	printArms(w, fmt.Sprintf("только блюда, где применимы все три способа (%d)", len(common)), common)
	fmt.Fprintln(w, "диапазон ккал и БЖУ учитывает только неопределённость веса; смещение — среднее ln(оценка/истина)")
}

func printArms(w io.Writer, title string, rows []Row) {
	fmt.Fprintf(w, "\n%s\n", title)
	for _, arm := range Arms {
		fmt.Fprintf(w, "  %s\n", armTitles[arm])
		for _, m := range Metrics {
			s := Compute(rows, arm, m)
			if s.N == 0 {
				fmt.Fprintf(w, "    %-*s нет данных\n", summaryWidth, m.Name)
				continue
			}
			fmt.Fprintf(w, "    %-*s n=%-3d |ошибка| медиана %6.1f среднее %6.1f  MAPE %5.1f %%  медиана оценка/истина %.2f  смещение %+.2f  ±20 %%: %3.0f %%  ±30 %%: %3.0f %%  истина в диапазоне: %3.0f %%\n",
				summaryWidth, m.Name, s.N, s.MedianAbs, s.MeanAbs, s.MAPE, s.MedianRatio, s.Bias, s.Within20, s.Within30, s.Inside)
		}
	}
}

func PrintDish(w io.Writer, dish Dish, row Row) {
	fmt.Fprintf(w, "\n%s", dish.ID)
	if dish.Ingredients != "" {
		fmt.Fprintf(w, "  (%s)", dish.Ingredients)
	}
	fmt.Fprintln(w)
	if row.Error != "" {
		fmt.Fprintf(w, "  ошибка: %s\n", row.Error)
		return
	}
	t := row.Truth
	fmt.Fprintf(w, "  %-22s масса %5.0f  ккал %5.0f  Б %5.1f  Ж %5.1f  У %5.1f\n", "истина", t.Mass, t.Kcal, t.Protein, t.Fat, t.Carbs)
	for _, arm := range Arms {
		m, ok := row.Arms[arm]
		if !ok {
			fmt.Fprintf(w, "  %-22s не применим\n", armTitles[arm])
			continue
		}
		fmt.Fprintf(w, "  %-22s масса %5.0f  ккал %5.0f  Б %5.1f  Ж %5.1f  У %5.1f  (масса %0.f–%0.f)\n",
			armTitles[arm], m.Mass.Mid, m.Kcal.Mid, m.Protein.Mid, m.Fat.Mid, m.Carbs.Mid, m.Mass.Low, m.Mass.High)
	}
	if len(row.Notes) > 0 {
		fmt.Fprintf(w, "  заметки: %s\n", strings.Join(row.Notes, "; "))
	}
}
