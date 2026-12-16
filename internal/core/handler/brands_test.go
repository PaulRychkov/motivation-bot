package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type brandService struct {
	*fakeService
	rows map[string]models.BrandFood
}

func (s *brandService) BrandFood(_ context.Context, key string) (models.BrandFood, bool, error) {
	row, ok := s.rows[key]
	return row, ok, nil
}

func (s *brandService) SaveBrandFood(_ context.Context, in models.BrandFood) (models.BrandFood, error) {
	if in.Kcal > 900 {
		return models.BrandFood{}, fmt.Errorf("%w: слишком много", models.ErrInvalid)
	}
	s.rows[in.Key] = in
	return in, nil
}

func brandStand() (*brandService, *gin.Engine) {
	svc := &brandService{fakeService: newFakeService(), rows: map[string]models.BrandFood{}}
	return svc, New(svc, zap.NewNop(), testIngestToken)
}

func TestBrandEndpointsStoreAndReturnAProduct(t *testing.T) {
	svc, r := brandStand()

	w := doRequest(r, http.MethodGet, "/internal/v1/brands?key=zorvex%7C%D1%81%D1%83%D1%85%D0%B0%D1%80", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("an unknown key: %d %s", w.Code, w.Body.String())
	}

	body := `{"key":"zorvex|сухар","brand":"Zorvex","product":"сухарики","kcal":452,"protein":12.5,"fat":20,"carbs":55,"source":"http://shop-a.test/x","sources":["http://shop-a.test/x"],"found_at":"2026-12-16T09:00:00Z"}`
	w = doRequest(r, http.MethodPut, "/internal/v1/brands", body)
	if w.Code != http.StatusOK || svc.rows["zorvex|сухар"].Kcal != 452 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}

	w = doRequest(r, http.MethodGet, "/internal/v1/brands?key=zorvex%7C%D1%81%D1%83%D1%85%D0%B0%D1%80", "")
	var got models.BrandFood
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.Brand != "Zorvex" || got.Protein != 12.5 || len(got.Sources) != 1 {
		t.Fatalf("read: %d %s %v", w.Code, w.Body.String(), err)
	}
}

func TestBrandEndpointsReportMistakes(t *testing.T) {
	_, r := brandStand()
	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"no key", http.MethodGet, "/internal/v1/brands", "", http.StatusBadRequest},
		{"blank key", http.MethodGet, "/internal/v1/brands?key=%20", "", http.StatusBadRequest},
		{"broken body", http.MethodPut, "/internal/v1/brands", `{"key":`, http.StatusBadRequest},
		{"invalid product", http.MethodPut, "/internal/v1/brands", `{"key":"k","kcal":5000}`, http.StatusBadRequest},
	} {
		w := doRequest(r, tc.method, tc.path, tc.body)
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d: %s", tc.name, w.Code, tc.want, w.Body.String())
		}
	}
}
