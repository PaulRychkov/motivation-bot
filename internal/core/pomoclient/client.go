package pomoclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type Client struct {
	base  string
	token string
	http  *http.Client
}

func New(baseURL string) *Client {
	return &Client{base: baseURL, http: &http.Client{Timeout: 15 * time.Second}}
}

func NewWithToken(baseURL, token string) *Client {
	c := New(baseURL)
	c.token = token
	return c
}

func (c *Client) DayPlan(ctx context.Context) ([]map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/plan", nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pomodoro request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read pomodoro response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pomodoro %s: %s", resp.Status, string(body))
	}
	var wrapped struct {
		Slots []map[string]any `json:"slots"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("parse pomodoro response: %w", err)
	}
	return wrapped.Slots, nil
}

type State struct {
	Phase          string     `json:"phase"`
	StartedAt      *time.Time `json:"started_at"`
	CompletedToday int        `json:"completed_today"`
	CreditToday    float64    `json:"credit_today"`
	DayTotal       int        `json:"day_total"`
}

func (c *Client) State(ctx context.Context) (*State, error) {
	if c == nil {
		return nil, fmt.Errorf("pomodoro url not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/state", nil)
	if err != nil {
		return nil, fmt.Errorf("build state request: %w", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch pomodoro state: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch pomodoro state: unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read pomodoro state: %w", err)
	}
	var st State
	if err := json.Unmarshal(body, &st); err != nil {
		return nil, fmt.Errorf("decode pomodoro state: %w", err)
	}
	return &st, nil
}

const fullCreditTwelfths = 12

type Session struct {
	ID                     string     `json:"id"`
	Kind                   string     `json:"kind"`
	StartedAt              time.Time  `json:"started_at"`
	EndedAt                *time.Time `json:"ended_at"`
	PlannedDurationSeconds int        `json:"planned_duration_seconds"`
	Outcome                *string    `json:"outcome"`
	PausedAt               *time.Time `json:"paused_at"`
	PausedTotalSeconds     int        `json:"paused_total_seconds"`
	Label                  *string    `json:"label"`
	TaskTitleSnapshot      *string    `json:"task_title_snapshot"`
	FocusSeconds           *int       `json:"focus_seconds"`
	CreditTwelfths         *int       `json:"credit_twelfths"`
}

func (s Session) Credit() float64 {
	switch {
	case s.Kind != "focus" || s.EndedAt == nil:
		return 0
	case s.CreditTwelfths != nil:
		return float64(*s.CreditTwelfths) / fullCreditTwelfths
	case s.Outcome != nil && *s.Outcome == "completed":
		return 1
	}
	return 0
}

func (s Session) WorkedUntil(now time.Time) (time.Time, bool) {
	switch {
	case s.Kind != "focus":
		return time.Time{}, false
	case s.EndedAt != nil:
		return *s.EndedAt, true
	case s.PausedAt != nil:
		return *s.PausedAt, true
	}
	return now, true
}

func (s Session) Title() string {
	if s.TaskTitleSnapshot != nil && *s.TaskTitleSnapshot != "" {
		return *s.TaskTitleSnapshot
	}
	if s.Label != nil {
		return *s.Label
	}
	return ""
}

func (s Session) Settled(now time.Time) Session {
	due := s.StartedAt.Add(time.Duration(s.PlannedDurationSeconds+s.PausedTotalSeconds) * time.Second)
	if s.EndedAt != nil || !due.Before(now) {
		return s
	}
	if s.PausedAt != nil {
		due = *s.PausedAt
	}
	s.EndedAt = &due
	return s
}

func (c *Client) Sessions(ctx context.Context, from, to time.Time) ([]Session, error) {
	q := url.Values{}
	q.Set("from", from.UTC().Format(time.RFC3339))
	q.Set("to", to.UTC().Format(time.RFC3339))
	body, err := c.get(ctx, "/api/v1/sessions?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var wrapped struct {
		Sessions []Session `json:"sessions"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode pomodoro sessions: %w", err)
	}
	now := time.Now()
	for i, s := range wrapped.Sessions {
		wrapped.Sessions[i] = s.Settled(now)
	}
	return wrapped.Sessions, nil
}

type ActivityStatus struct {
	Tracking  bool       `json:"tracking"`
	Kind      string     `json:"kind"`
	Activity  string     `json:"activity"`
	Category  string     `json:"category"`
	App       string     `json:"app"`
	Title     string     `json:"title"`
	RestSince *time.Time `json:"rest_since"`
}

func (c *Client) ActivityStatus(ctx context.Context) (*ActivityStatus, error) {
	raw, err := c.get(ctx, "/api/v1/activity/status")
	if err != nil {
		return nil, err
	}
	var st ActivityStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("decode activity status: %w", err)
	}
	return &st, nil
}

func (c *Client) LaptopReport(ctx context.Context, date, timezone string) ([]byte, error) {
	q := url.Values{}
	q.Set("date", date)
	q.Set("source", "laptop")
	if timezone != "" {
		q.Set("tz", timezone)
	}
	return c.get(ctx, "/api/v1/activity/report?"+q.Encode())
}

type OfflineBatch struct {
	Source   string                 `json:"source"`
	From     time.Time              `json:"from"`
	To       time.Time              `json:"to"`
	Segments []logic.OfflineSegment `json:"segments"`
}

func (c *Client) ReplaceOffline(ctx context.Context, batch OfflineBatch) error {
	body, err := json.Marshal(batch)
	if err != nil {
		return fmt.Errorf("marshal offline activity: %w", err)
	}
	_, err = c.do(ctx, http.MethodPut, "/api/v1/activity/offline", body)
	return err
}

func (c *Client) SaveDayStarts(ctx context.Context, starts []models.DayStart) error {
	body, err := json.Marshal(map[string]any{"days": starts})
	if err != nil {
		return fmt.Errorf("marshal day starts: %w", err)
	}
	_, err = c.do(ctx, http.MethodPut, "/api/v1/days", body)
	return err
}

func (c *Client) get(ctx context.Context, path string) ([]byte, error) {
	return c.do(ctx, http.MethodGet, path, nil)
}

func (c *Client) do(ctx context.Context, method, path string, payload []byte) ([]byte, error) {
	if c == nil || c.base == "" {
		return nil, fmt.Errorf("pomodoro url not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build pomodoro request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pomodoro request %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read pomodoro response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pomodoro %s %s: %s", path, resp.Status, string(body))
	}
	return body, nil
}
