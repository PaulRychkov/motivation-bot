package coreclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestBrandFoodReadsWhatCoreStoresAndReportsAbsence(t *testing.T) {
	var saved models.BrandFood
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Query().Get("key") == "zorvex|сухар":
			_ = json.NewEncoder(w).Encode(models.BrandFood{Key: "zorvex|сухар", Brand: "Zorvex", Kcal: 452, Sources: []string{"http://shop-a.test/x"}})
		case r.Method == http.MethodGet && r.URL.Query().Get("key") == "broken":
			http.Error(w, `{"error":{"code":"internal","message":"база недоступна"}}`, http.StatusInternalServerError)
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"продукт бренда не найден"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/brands":
			if err := json.NewDecoder(r.Body).Decode(&saved); err != nil {
				t.Error(err)
			}
			_ = json.NewEncoder(w).Encode(saved)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	c := New(srv.URL)
	ctx := context.Background()

	food, found, err := c.BrandFood(ctx, "zorvex|сухар")
	if err != nil || !found || food.Kcal != 452 || len(food.Sources) != 1 {
		t.Fatalf("found: %+v %v %v", food, found, err)
	}
	if _, found, err := c.BrandFood(ctx, "unknown"); err != nil || found {
		t.Fatalf("absent: found=%v err=%v", found, err)
	}
	if _, found, err := c.BrandFood(ctx, "broken"); err == nil || found {
		t.Fatalf("a server error must stay an error: found=%v err=%v", found, err)
	}
	if err := c.SaveBrandFood(ctx, models.BrandFood{Key: "k", Brand: "Zorvex", Missing: true}); err != nil || saved.Key != "k" || !saved.Missing {
		t.Fatalf("save: %+v %v", saved, err)
	}
}
