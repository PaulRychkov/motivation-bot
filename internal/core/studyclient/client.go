package studyclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	base  string
	token string
	http  *http.Client
}

type Week struct {
	Done   int `json:"done"`
	Goal   int `json:"goal"`
	Streak int `json:"streak"`
}

type Brief struct {
	Date    string   `json:"date"`
	Minutes int      `json:"minutes"`
	Answers int      `json:"answers"`
	Lessons []string `json:"lessons"`
	Cards   int      `json:"cards"`
	Week    Week     `json:"week"`
}

func New(baseURL, token string) *Client {
	if baseURL == "" {
		return nil
	}
	return &Client{base: baseURL, token: token, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) Brief(ctx context.Context, date string) (Brief, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/brief?date="+url.QueryEscape(date), nil)
	if err != nil {
		return Brief{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return Brief{}, fmt.Errorf("study request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Brief{}, fmt.Errorf("read study response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Brief{}, fmt.Errorf("study %s: %.300s", resp.Status, body)
	}
	var brief Brief
	if err := json.Unmarshal(body, &brief); err != nil {
		return Brief{}, fmt.Errorf("parse study response: %w", err)
	}
	return brief, nil
}
