package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type oneBrand struct{ asked []brand.Query }

func (b *oneBrand) FindAll(_ context.Context, queries []brand.Query) []brand.Found {
	b.asked = append(b.asked, queries...)
	out := make([]brand.Found, len(queries))
	for i, q := range queries {
		if q.Said == "Чокобой" {
			out[i] = brand.Found{OK: true, Food: models.BrandFood{Title: "Choco Boy", Kcal: 533, Protein: 6, Fat: 27, Carbs: 62, PackGrams: 45, Source: "https://choco.example"}}
		}
	}
	return out
}

func recordedCandy(t *testing.T, words string, brands Brands) (*Static, *[]models.MealRevise) {
	t.Helper()
	const record = "7d4c50f7-c9dc-52c5-977f-1738a14b17fe"
	var sent []models.MealRevise
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/open") {
			_ = json.NewEncoder(w).Encode(map[string]any{"found": true, "estimate": models.OpenEstimate{Record: record, Lines: []models.MealLine{
				{Name: "Чокобой", Said: "1/3 маленькой пачки", Grams: 57}, {Name: "Доритос", Said: "15г", Grams: 15},
			}}})
			return
		}
		var in models.MealRevise
		_ = json.NewDecoder(r.Body).Decode(&in)
		sent = append(sent, in)
		_ = json.NewEncoder(w).Encode(models.MealRevision{Record: record, Answer: "80 ккал", Card: "card"})
	}))
	t.Cleanup(core.Close)
	tasks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		data, _ := json.Marshal(map[string]any{"items": []map[string]any{{"name": "Чокобой", "grams": 57}, {"name": "Доритос", "grams": 15}}})
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": record, "kind": "meal", "data": json.RawMessage(data)}})
	}))
	t.Cleanup(tasks.Close)
	tool := NewStatic()
	FormScope{Core: coreclient.New(core.URL), Tasks: tasks.URL, ChatID: 7, Desk: &Desk{}, Said: words, Asked: words, Now: time.Now, Brands: brands}.addMeal(tool)
	return tool, &sent
}

func TestAMarkMissedInTheRecordIsSearchedByTheCorrection(t *testing.T) {
	brands := &oneBrand{}
	tool, sent := recordedCandy(t, "Чокобой 1/3 маленькой пачки, Доритос 15г", brands)
	_, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"Чокобой","brand":"Choco Boy","brand_said":"Чокобой","generic":"печенье с шоколадом"}]}`))
	if err != nil || len(*sent) != 1 || len(brands.asked) != 1 || !strings.Contains(brands.asked[0].Product, "маленьк") {
		t.Fatalf("%v, sent %+v, searched %+v", err, *sent, brands.asked)
	}
	if it := (*sent)[0].Items[0]; it.Label.Pack != 45 || it.Per100["kcal"] != 533 || it.Brand != "Choco Boy Чокобой" || !it.Label.Sized {
		t.Errorf("the page did not reach the record: %+v", it)
	}

	out, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"Доритос","brand":"Doritos","brand_said":"Доритос","generic":"кукурузные чипсы"}]}`))
	if err != nil || !strings.Contains(out, brandAbsent) || (*sent)[1].Items[0].Generic != "кукурузные чипсы" || (*sent)[1].Items[0].Brand == "" {
		t.Errorf("a mark nobody found must be told: %v, %s, %+v", err, out, (*sent)[1:])
	}
}

func TestTheGramsOfOneFoodAreNotGivenToAnother(t *testing.T) {
	tool, sent := recordedCandy(t, "Чокобой 1/3 маленькой пачки\nДоритос 15г", nil)
	_, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"Чокобой","grams":15}]}`))
	if err == nil || !strings.Contains(err.Error(), "Доритос") || len(*sent) != 0 {
		t.Errorf("the grams of the chips were written to the candy: %v, %+v", err, *sent)
	}
	if _, _, err := tool.Execute(context.Background(), "revise_meal", json.RawMessage(`{"meal":"7d4c50f7","items":[{"name":"Чокобой","pack_g":45}]}`)); err != nil || len(*sent) != 1 || (*sent)[0].Items[0].PackG != 45 {
		t.Errorf("the guess of the pack: %v, %+v", err, *sent)
	}
}
