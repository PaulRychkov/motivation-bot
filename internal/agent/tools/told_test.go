package tools

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

func answeredNextMorning(t *testing.T) (*Static, *openedForms, time.Time) {
	t.Helper()
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	zone := time.FixedZone("UTC+5", 5*3600)
	told := time.Date(2026, 12, 22, 22, 58, 0, 0, zone)
	tool := NewStatic()
	FormScope{
		Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: "Сегодня капучино", Asked: "Сегодня капучино",
		Told: told, Now: func() time.Time { return time.Date(2026, 12, 23, 9, 25, 0, 0, zone) },
	}.addMeal(tool)
	return tool, forms, told
}

func TestTodayIsTheDayHeWroteIt(t *testing.T) {
	const cup = `"items":[{"name":"капучино","english":"cappuccino","amount":"","group":"dairy"}]}`
	for date, want := range map[string]string{"2026-12-22": "2026-12-22", "сегодня": "2026-12-22", "вчера": "2026-12-21", "2025-12-21": "2026-12-21", "2025-12-30": "2025-12-30"} {
		tool, forms, _ := answeredNextMorning(t)
		if _, err := logMeal(t, tool, `{"date":"`+date+`",`+cup); err != nil {
			t.Fatalf("%s: %v", date, err)
		}
		if got := forms.meals()[0].Date; got != want {
			t.Errorf("%s was recorded for %s, want %s", date, got, want)
		}
	}
	tool, forms, told := answeredNextMorning(t)
	if _, err := logMeal(t, tool, `{"date":"2026-12-23",`+cup); err == nil || !strings.Contains(err.Error(), "2026-12-22") || len(forms.meals()) != 0 {
		t.Errorf("food of the evening was recorded for the next day: %v", err)
	}
	if _, err := logMeal(t, tool, `{`+cup); err != nil {
		t.Fatal(err)
	}
	if at := forms.meals()[0].At; at == nil || !at.Equal(told) {
		t.Errorf("without a day it was eaten at %v, he wrote at %v", at, told)
	}
}

func TestTwoFoodsOfOneBrandAreTwoSearches(t *testing.T) {
	desk := &Desk{}
	brands := brandsByProduct{"картошка": {Title: "Fries - Small", Kcal: 288.7}}
	ask := func(products ...string) []brand.Found {
		var queries []brand.Query
		for _, product := range products {
			queries = append(queries, brand.Query{Brand: "Hardee's", Said: "Хардис", Product: product})
		}
		return desk.lookup(context.Background(), brands, queries)
	}
	ask("Хардис маленький залапенио бургер маленький", "Хардис маленткач картошка маленькая")
	again := ask("Хардис маленький залапенио бургер маленький", "Хардис маленькая картошка маленькая")
	if again[0].OK || !again[1].OK {
		t.Errorf("the burger got %+v, the fries %+v", again[0], again[1])
	}
}

type brandsByProduct map[string]models.BrandFood

func (b brandsByProduct) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	out := make([]brand.Found, len(queries))
	for i, q := range queries {
		for product, food := range b {
			if strings.Contains(q.Product, product) {
				out[i] = brand.Found{Food: food, OK: true}
			}
		}
	}
	return out
}

func TestAnAdditionForEachIsCountedForAllOfThem(t *testing.T) {
	const words = "Сегодня\n2 бутерброда с курицей 1 плавленным листом сыра на каждый, огурец\nкапучино 0.3"
	for _, amount := range []string{"1 на каждый", "1 лист", ""} {
		forms := &openedForms{}
		srv := httptest.NewServer(forms)
		tool := NewStatic()
		FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, Now: time.Now}.addMeal(tool)
		_, err := logMeal(t, tool, `{"items":[{"name":"бутерброд с курицей","english":"chicken sandwich","amount":"2","group":"ready_dishes"},{"name":"плавленый сыр","english":"processed cheese","amount":"`+amount+`","addition":true,"group":"cheese"},{"name":"капучино","english":"cappuccino","amount":"0.3","group":"dairy"}]}`)
		srv.Close()
		if err != nil {
			t.Fatalf("%q: %v", amount, err)
		}
		items := forms.meals()[0].Items
		tables, _ := portion.DefaultTables()
		if got := tables.ParseAmount(items[1].Amount); got.Count != 2 {
			t.Errorf("%q: the cheese for two sandwiches is %q", amount, items[1].Amount)
		}
		if items[0].Amount != "2" || items[2].Amount != "0.3" {
			t.Errorf("%q: the neighbours changed: %q, %q", amount, items[0].Amount, items[2].Amount)
		}
	}
}
