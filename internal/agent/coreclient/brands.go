package coreclient

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (c *Client) BrandFood(ctx context.Context, key string) (models.BrandFood, bool, error) {
	var out models.BrandFood
	err := c.do(ctx, http.MethodGet, "/internal/v1/brands?key="+url.QueryEscape(key), nil, &out)
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return models.BrandFood{}, false, nil
	}
	if err != nil {
		return models.BrandFood{}, false, err
	}
	return out, true, nil
}

func (c *Client) SaveBrandFood(ctx context.Context, in models.BrandFood) error {
	return c.do(ctx, http.MethodPut, "/internal/v1/brands", in, nil)
}
