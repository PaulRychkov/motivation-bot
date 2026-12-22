package tools

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
)

func toldAt(t *testing.T, now time.Time, args string) *time.Time {
	t.Helper()
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Now: func() time.Time { return now }}.addMeal(tool)
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	return forms.meals()[0].At
}

func TestADinnerToldAfterMidnightBelongsToThePreviousDay(t *testing.T) {
	night := time.Date(2026, 3, 5, 0, 30, 0, 0, time.UTC)
	dinner := `{"time":"23:00","items":[{"name":"плов","amount":""}]}`
	if at := toldAt(t, night, dinner); at == nil || !at.Equal(time.Date(2026, 3, 4, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("23:00 told at half past midnight: %v", at)
	}
	if at := toldAt(t, night, `{"time":"00:10","items":[{"name":"плов","amount":""}]}`); at == nil || !at.Equal(time.Date(2026, 3, 5, 0, 10, 0, 0, time.UTC)) {
		t.Errorf("00:10 told at half past midnight: %v", at)
	}
	if at := toldAt(t, night, `{"date":"сегодня","time":"23:00","items":[{"name":"плов","amount":""}]}`); at == nil || !at.Equal(time.Date(2026, 3, 5, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("a day named by the user is not moved: %v", at)
	}
	afternoon := time.Date(2026, 3, 5, 13, 0, 0, 0, time.UTC)
	if at := toldAt(t, afternoon, `{"time":"12:20","items":[{"name":"плов","amount":""}]}`); at == nil || !at.Equal(time.Date(2026, 3, 5, 12, 20, 0, 0, time.UTC)) {
		t.Errorf("a time that has passed: %v", at)
	}
	if at := toldAt(t, afternoon, `{"time":"13:20","items":[{"name":"плов","amount":""}]}`); at == nil || !at.Equal(time.Date(2026, 3, 5, 13, 20, 0, 0, time.UTC)) {
		t.Errorf("a time within the hour that core still accepts: %v", at)
	}
	if at := toldAt(t, night, `{"time":"2026-03-05 23:00","items":[{"name":"плов","amount":""}]}`); at == nil || !at.Equal(time.Date(2026, 3, 5, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("a full date is not moved: %v", at)
	}
}

func TestTheNeighbourDoesNotTakeTheAmountOfTheItem(t *testing.T) {
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	asked := "в 13:00 пообедал: курицу 150 г с гречкой, чай без сахара с печеньем"
	FormScope{Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Said: asked, Asked: asked}.addMeal(tool)
	args := `{"items":[{"name":"курица","amount":""},{"name":"гречка","amount":""},{"name":"чай","amount":""},{"name":"печенье","amount":""}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	items := forms.meals()[0].Items
	if !strings.Contains(items[0].Amount, "150") || strings.Contains(items[1].Amount, "150") || strings.Contains(items[1].Amount, "13") {
		t.Errorf("amounts %q %q", items[0].Amount, items[1].Amount)
	}
	if len(items[0].Flags) != 0 || len(items[1].Flags) != 0 || len(items[3].Flags) != 0 || len(items[2].Flags) != 1 || items[2].Flags[0] != "без сахара" {
		t.Errorf("flags %q %q %q %q", items[0].Flags, items[1].Flags, items[2].Flags, items[3].Flags)
	}
}

type stuckBrands struct{}

func (stuckBrands) FindAll(ctx context.Context, queries []brand.Query) []brand.Found {
	<-ctx.Done()
	out := make([]brand.Found, len(queries))
	for i := range out {
		out[i] = brand.Found{Err: ctx.Err()}
	}
	return out
}

func TestASlowBrandLookupNeitherBlocksTheRecordNorVanishes(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	forms := &openedForms{}
	srv := httptest.NewServer(forms)
	t.Cleanup(srv.Close)
	tool := NewStatic()
	FormScope{
		Core: coreclient.New(srv.URL), ChatID: 7, Desk: &Desk{}, Shelf: &foodphoto.Shelf{}, Said: "полпачки крокко сырных",
		Brands: stuckBrands{}, BrandTimeout: 50 * time.Millisecond, Log: zap.New(core),
	}.addMeal(tool)
	started := time.Now()
	args := `{"items":[{"name":"чипсы сырные","amount":"полпачки","brand":"Krokko","brand_said":"крокко","generic":"картофельные чипсы","group":"other"}]}`
	if _, err := logMeal(t, tool, args); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("a stuck lookup held the record for %v", took)
	}
	meals := forms.meals()
	if len(meals) != 1 || len(meals[0].Items) != 1 || len(meals[0].Items[0].Per100) != 0 {
		t.Fatalf("meals %+v", meals)
	}
	entries := logs.All()
	if len(entries) != 1 || !strings.Contains(entries[0].ContextMap()["error"].(string), "deadline") || entries[0].ContextMap()["brand"] != "Krokko" {
		t.Errorf("the failure of the lookup was not logged: %+v", entries)
	}
}
