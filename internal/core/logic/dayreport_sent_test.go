package logic

import (
	"slices"
	"testing"
)

func TestASentRatingIsComparedWithTodaysData(t *testing.T) {
	sent := "Итог дня, пт 11.12: 4 ч полезного времени из 6 ч, оценка 7,3 из 10\nОтвлечения 2 ч"
	same := CompareSent("12.12 в 00:05", sent, "Итог дня, пт 11.12: 4 ч полезного времени из 6 ч, оценка 7,3 из 10 по неполным данным\nОтвлечения 2 ч")
	if same.Score != "7,3 из 10" || same.ScoreNow != "" || same.Added != nil {
		t.Fatalf("the same rating: %+v", same)
	}
	later := CompareSent("12.12 в 00:05", sent, "Итог дня, пт 11.12: 5 ч полезного времени из 6 ч, оценка 8 из 10\nОтвлечения 2 ч")
	if later.Score != "7,3 из 10" || later.ScoreNow != "8 из 10" || !slices.Equal(later.Added, []string{"Итог дня, пт 11.12: 5 ч полезного времени из 6 ч, оценка 8 из 10"}) || len(later.Gone) != 1 {
		t.Fatalf("both ratings and what changed: %+v", later)
	}
	if ScoreIn("Итог дня: ноутбук не виден, оценки нет") != "без оценки" {
		t.Fatal("no rating in the text")
	}
}
