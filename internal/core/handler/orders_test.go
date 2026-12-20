package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type orderService struct {
	*fakeService
	orders []models.Order
}

func (s *orderService) LatestOrder(_ context.Context, chatID int64) (models.Order, bool, error) {
	if chatID != 42 {
		return models.Order{}, false, models.ErrNotFound
	}
	if len(s.orders) == 0 {
		return models.Order{}, false, nil
	}
	return s.orders[len(s.orders)-1], true, nil
}

func (s *orderService) RecentOrders(_ context.Context, chatID int64, limit int) ([]models.Order, error) {
	if chatID != 42 {
		return nil, models.ErrNotFound
	}
	var out []models.Order
	for i := len(s.orders) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, s.orders[i])
	}
	return out, nil
}

func (s *orderService) GetOrder(_ context.Context, chatID int64, id uuid.UUID) (models.Order, error) {
	for _, o := range s.orders {
		if chatID == 42 && o.ID == id {
			return o, nil
		}
	}
	return models.Order{}, models.ErrNotFound
}

func (s *orderService) SaveOrder(_ context.Context, chatID int64, in models.Order) (models.Order, error) {
	if chatID != 42 {
		return models.Order{}, models.ErrNotFound
	}
	if in.Status == "waiting" {
		return models.Order{}, fmt.Errorf("%w: неизвестный статус заказа", models.ErrInvalid)
	}
	if in.ID == uuid.Nil {
		in.ID = uuid.New()
	}
	s.orders = append(s.orders, in)
	return in, nil
}

func orderStand() (*orderService, *gin.Engine) {
	svc := &orderService{fakeService: newFakeService()}
	return svc, New(svc, zap.NewNop(), testIngestToken)
}

func TestOrderEndpoints(t *testing.T) {
	svc, r := orderStand()

	w := doRequest(r, http.MethodGet, "/internal/v1/orders/42/latest", "")
	if w.Code != http.StatusOK || w.Body.String() != `{"order":null}` {
		t.Fatalf("a chat without orders: %d %s", w.Code, w.Body.String())
	}

	w = doRequest(r, http.MethodPut, "/internal/v1/orders/42", `{"status":"open","task":"узнать вес","said":["сколько я вешу"],"needs":[{"id":1,"must":"назвать вес","check":"есть число"}],"format":{"max_words":20}}`)
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var saved models.Order
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.ID == uuid.Nil || saved.Task != "узнать вес" || len(saved.Needs) != 1 || saved.Format.Data().MaxWords != 20 || len(svc.orders) != 1 {
		t.Fatalf("the order did not reach the service: %+v", saved)
	}

	w = doRequest(r, http.MethodGet, "/internal/v1/orders/42/latest", "")
	var latest struct {
		Order *models.Order `json:"order"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &latest); err != nil || w.Code != http.StatusOK || latest.Order == nil || latest.Order.ID != saved.ID {
		t.Fatalf("latest: %d %s %v", w.Code, w.Body.String(), err)
	}

	w = doRequest(r, http.MethodGet, "/internal/v1/orders/42/recent?limit=3", "")
	var recent struct {
		Orders []models.Order `json:"orders"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &recent); err != nil || w.Code != http.StatusOK || len(recent.Orders) != 1 || recent.Orders[0].ID != saved.ID {
		t.Fatalf("recent: %d %s %v", w.Code, w.Body.String(), err)
	}

	w = doRequest(r, http.MethodGet, "/internal/v1/orders/42/"+saved.ID.String(), "")
	var one models.Order
	if err := json.Unmarshal(w.Body.Bytes(), &one); err != nil || w.Code != http.StatusOK || one.ID != saved.ID || one.Task != "узнать вес" {
		t.Fatalf("by id: %d %s %v", w.Code, w.Body.String(), err)
	}
}

func TestOrderEndpointsReportMistakes(t *testing.T) {
	_, r := orderStand()
	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"unknown order", http.MethodGet, "/internal/v1/orders/42/" + uuid.NewString(), "", http.StatusNotFound},
		{"order id is not a UUID", http.MethodGet, "/internal/v1/orders/42/nope", "", http.StatusBadRequest},
		{"chat id is not a number", http.MethodGet, "/internal/v1/orders/abc/latest", "", http.StatusBadRequest},
		{"unknown chat on latest", http.MethodGet, "/internal/v1/orders/7/latest", "", http.StatusNotFound},
		{"unknown chat on recent", http.MethodGet, "/internal/v1/orders/7/recent", "", http.StatusNotFound},
		{"unknown chat on save", http.MethodPut, "/internal/v1/orders/7", `{"status":"open"}`, http.StatusNotFound},
		{"invalid order", http.MethodPut, "/internal/v1/orders/42", `{"status":"waiting"}`, http.StatusBadRequest},
		{"broken body", http.MethodPut, "/internal/v1/orders/42", `{"status":`, http.StatusBadRequest},
	} {
		w := doRequest(r, tc.method, tc.path, tc.body)
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d: %s", tc.name, w.Code, tc.want, w.Body.String())
		}
	}
}
