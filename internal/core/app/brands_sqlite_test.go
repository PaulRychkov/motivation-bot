package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func foundBrandFood(key string) models.BrandFood {
	return models.BrandFood{
		Key: key, Brand: "Zorvex", Product: "сухарики лосось сыр", Title: "Zorvex сухарики",
		Kcal: 452, Protein: 12.5, Fat: 20, Carbs: 55, Fiber: 3, PackGrams: 40, PieceGrams: 10, Pieces: 4,
		Source: "http://shop-a.test/zorvex", Sources: []string{"http://shop-a.test/zorvex", "http://shop-b.test/zorvex"},
		FoundAt: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC),
	}
}

func TestBrandFoodIsStoredAndReadBack(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, found, err := a.BrandFood(ctx, "zorvex|сухар"); err != nil || found {
		t.Fatalf("an empty table: found=%v err=%v", found, err)
	}
	saved, err := a.SaveBrandFood(ctx, foundBrandFood("zorvex|сухар"))
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := a.BrandFood(ctx, "zorvex|сухар")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if got.Kcal != 452 || got.Protein != 12.5 || got.Pieces != 4 || got.PackGrams != 40 || got.Missing || got.Source != saved.Source {
		t.Fatalf("%+v", got)
	}
	if len(got.Sources) != 2 || got.Sources[1] != "http://shop-b.test/zorvex" || !got.FoundAt.Equal(saved.FoundAt) {
		t.Fatalf("sources or time: %+v", got)
	}
}

func TestSavingABrandFoodAgainReplacesIt(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, err := a.SaveBrandFood(ctx, models.BrandFood{Key: "k", Brand: "Zorvex", Missing: true}); err != nil {
		t.Fatal(err)
	}
	if row, _, _ := a.BrandFood(ctx, "k"); !row.Missing || len(row.Sources) != 0 || row.FoundAt.IsZero() {
		t.Fatalf("the remembered nothing: %+v", row)
	}
	if _, err := a.SaveBrandFood(ctx, foundBrandFood("k")); err != nil {
		t.Fatal(err)
	}
	row, found, err := a.BrandFood(ctx, "k")
	if err != nil || !found || row.Missing || row.Kcal != 452 || len(row.Sources) != 2 {
		t.Fatalf("the upsert: %+v found=%v err=%v", row, found, err)
	}
	var rows int64
	if err := a.DB.Model(&models.BrandFood{}).Count(&rows).Error; err != nil || rows != 1 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
}

func TestBrandFoodWithNonsenseIsRefused(t *testing.T) {
	a := sqliteApp(t, "")
	for name, mutate := range map[string]func(*models.BrandFood){
		"no key":                 func(f *models.BrandFood) { f.Key = " " },
		"negative energy":        func(f *models.BrandFood) { f.Kcal = -1 },
		"energy too high":        func(f *models.BrandFood) { f.Kcal = 1200 },
		"negative weight":        func(f *models.BrandFood) { f.PackGrams = -5 },
		"found without a source": func(f *models.BrandFood) { f.Source = "" },
	} {
		food := foundBrandFood("k")
		mutate(&food)
		if _, err := a.SaveBrandFood(context.Background(), food); !errors.Is(err, models.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
