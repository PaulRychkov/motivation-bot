package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type recordSet struct {
	Reps   float64 `json:"reps"`
	Weight float64 `json:"weight"`
}

type recordExercise struct {
	Name   string      `json:"name"`
	Sets   float64     `json:"sets"`
	Reps   float64     `json:"reps"`
	Weight float64     `json:"weight"`
	BySet  []recordSet `json:"by_set"`
}

type recordData struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	Items  []struct {
		Name      string  `json:"name"`
		Grams     float64 `json:"grams"`
		Nutrients struct {
			Kcal    float64 `json:"kcal"`
			Protein float64 `json:"protein"`
			Fat     float64 `json:"fat"`
			Carbs   float64 `json:"carbs"`
		} `json:"nutrients"`
	} `json:"items"`
	Groups []struct {
		Name      string           `json:"name"`
		Sets      float64          `json:"sets"`
		Skipped   bool             `json:"skipped"`
		Exercises []recordExercise `json:"exercises"`
	} `json:"groups"`
}

func shortNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func (s recordSet) String() string {
	return shortNumber(s.Weight) + "×" + shortNumber(s.Reps)
}

func (e recordExercise) String() string {
	if len(e.BySet) > 0 {
		sets := make([]string, len(e.BySet))
		for i, s := range e.BySet {
			sets[i] = s.String()
		}
		return e.Name + " " + strings.Join(sets, ", ")
	}
	text := e.Name + " подходов " + shortNumber(e.Sets)
	if e.Weight > 0 || e.Reps > 0 {
		text += " по " + recordSet{Reps: e.Reps, Weight: e.Weight}.String()
	}
	return text
}

func readable(raw json.RawMessage) (string, bool) {
	var data recordData
	if json.Unmarshal(raw, &data) != nil || len(data.Items)+len(data.Groups) == 0 {
		return "", false
	}
	var parts []string
	var kcal, protein float64
	for _, i := range data.Items {
		n := i.Nutrients
		kcal, protein = kcal+n.Kcal, protein+n.Protein
		parts = append(parts, fmt.Sprintf("%s %.0f г %.0f ккал Б%.0f Ж%.0f У%.0f", i.Name, i.Grams, n.Kcal, n.Protein, n.Fat, n.Carbs))
	}
	if len(data.Items) > 0 {
		parts = append(parts, fmt.Sprintf("всего %.0f ккал Б%.0f", kcal, protein))
	}
	for _, g := range data.Groups {
		text := g.Name + " подходов " + shortNumber(g.Sets)
		if g.Skipped {
			text = g.Name + " пропущено"
		}
		var exercises []string
		for _, e := range g.Exercises {
			exercises = append(exercises, e.String())
		}
		if len(exercises) > 0 {
			text += " (" + strings.Join(exercises, "; ") + ")"
		}
		parts = append(parts, text)
	}
	head := strings.TrimSpace(data.Title + " " + data.Status)
	return "«" + head + "»: " + strings.Join(parts, " | "), true
}
