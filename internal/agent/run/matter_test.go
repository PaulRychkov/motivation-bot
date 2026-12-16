package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestOpenMatterTellsWhatWasSaidAboutTheMeal(t *testing.T) {
	loc := time.FixedZone("+05", 5*3600)
	at := time.Date(2026, 12, 15, 17, 17, 0, 0, time.UTC)
	e := models.OpenEstimate{
		Number: "7c41aa02", Date: "2026-12-15", Title: "еда за день", RecordedAt: at, RevisedAt: at.Add(4 * time.Minute),
		Kcal: 2210, Protein: 96, Fat: 70, Carbs: 250, FirstKcal: 2640,
		Verdicts: []models.EstimateVerdict{{Verdict: "lower", Before: 2640, After: 2210, At: at.Add(4 * time.Minute)}},
	}
	text := matterText(e, at.Add(10*time.Minute), loc)
	for _, want := range []string{"Еда за день, 15 декабря, запись #7c41aa02: 2210 ккал", "Сначала было 2640", "меньше в 22:21, 2640 → 2210", "revise_meal с meal=7c41aa02"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	e.Closed = true
	if matterText(e, at.Add(30*time.Minute), loc) == "" {
		t.Error("a just confirmed estimate may still be changed")
	}
	if matterText(e, at.Add(3*time.Hour), loc) != "" {
		t.Error("a confirmed estimate must leave the conversation in an hour")
	}
}
