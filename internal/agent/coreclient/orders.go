package coreclient

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (c *Client) LatestOrder(ctx context.Context, chatID int64) (models.Order, bool, error) {
	var out struct {
		Order *models.Order `json:"order"`
	}
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/orders/%d/latest", chatID), nil, &out); err != nil || out.Order == nil {
		return models.Order{}, false, err
	}
	return *out.Order, true, nil
}

func (c *Client) RecentOrders(ctx context.Context, chatID int64, limit int) ([]models.Order, error) {
	var out struct {
		Orders []models.Order `json:"orders"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/orders/%d/recent?limit=%d", chatID, limit), nil, &out)
	return out.Orders, err
}

func (c *Client) Order(ctx context.Context, chatID int64, id uuid.UUID) (models.Order, error) {
	var out models.Order
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/orders/%d/%s", chatID, id), nil, &out)
	return out, err
}

func (c *Client) SaveOrder(ctx context.Context, chatID int64, in models.Order) (models.Order, error) {
	var out models.Order
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/internal/v1/orders/%d", chatID), in, &out)
	return out, err
}
