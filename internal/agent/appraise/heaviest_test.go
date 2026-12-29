package appraise

import (
	"slices"
	"strings"
	"testing"
)

func TestAPieceWithoutAPrintedWeightIsNotTheWholeBox(t *testing.T) {
	row := Row{Name: "конфета", Said: "1 штука", Most: 30}
	box := answered{Grams: 300, Kcal100: 600, Protein: 8, Fat: 42, Carbs: 47, Fiber: 0}
	heavy := func(a answered) bool {
		return slices.ContainsFunc(a.faults(row), func(fault string) bool { return strings.Contains(fault, "веса одной штуки") })
	}
	if !heavy(box) {
		t.Fatalf("the box passed for one piece: %v", box.faults(row))
	}
	if got := box.settled(row); got.Grams != 30 {
		t.Fatalf("%v g are kept for one piece", got.Grams)
	}
	piece := box
	piece.Grams = 12
	if heavy(piece) || piece.settled(row).Grams != 12 {
		t.Fatalf("an ordinary piece was corrected: %v", piece.settled(row).Grams)
	}
}
