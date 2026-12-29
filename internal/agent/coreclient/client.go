package coreclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type Client struct {
	base    string
	http    *http.Client
	patient *http.Client
}

const (
	answerTimeout  = 15 * time.Second
	openingTimeout = 2 * time.Minute
)

func New(baseURL string) *Client {
	return &Client{base: baseURL, http: &http.Client{Timeout: answerTimeout}, patient: &http.Client{Timeout: openingTimeout}}
}

func (c *Client) EnsureProfile(ctx context.Context, chatID int64) (models.ChatProfile, bool, error) {
	var res models.EnsureProfileResult
	err := c.do(ctx, http.MethodPost, "/internal/v1/profiles/ensure", map[string]any{"chat_id": chatID}, &res)
	return res.Profile, res.Created, err
}

func (c *Client) Profile(ctx context.Context, chatID int64) (models.ChatProfile, error) {
	var p models.ChatProfile
	err := c.do(ctx, http.MethodGet, "/api/v1/profiles/"+strconv.FormatInt(chatID, 10), nil, &p)
	return p, err
}

func (c *Client) UpdateProfile(ctx context.Context, chatID int64, patch map[string]any) (models.ChatProfile, error) {
	var p models.ChatProfile
	err := c.do(ctx, http.MethodPatch, "/api/v1/profiles/"+strconv.FormatInt(chatID, 10), patch, &p)
	return p, err
}

func (c *Client) Dialog(ctx context.Context, chatID int64, limit int) ([]models.DialogMessage, error) {
	var res struct {
		Messages []models.DialogMessage `json:"messages"`
	}
	path := fmt.Sprintf("/internal/v1/dialog/%d?limit=%d", chatID, limit)
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res.Messages, err
}

func (c *Client) AppendDialog(ctx context.Context, chatID int64, in models.DialogAppend) error {
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/internal/v1/dialog/%d", chatID), in, nil)
}

func (c *Client) PendingInterventions(ctx context.Context, chatID int64) ([]models.Intervention, error) {
	var res struct {
		Interventions []models.Intervention `json:"interventions"`
	}
	path := "/internal/v1/interventions/pending"
	if chatID != 0 {
		path += "?chat_id=" + strconv.FormatInt(chatID, 10)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res.Interventions, err
}

func (c *Client) SetInterventionOutcome(ctx context.Context, id uuid.UUID, outcome string) error {
	path := "/internal/v1/interventions/" + id.String() + "/outcome"
	return c.do(ctx, http.MethodPost, path, map[string]any{"outcome": outcome}, nil)
}

func (c *Client) Notes(ctx context.Context) ([]models.AgentNote, error) {
	var res struct {
		Notes []models.AgentNote `json:"notes"`
	}
	err := c.do(ctx, http.MethodGet, "/internal/v1/notes", nil, &res)
	return res.Notes, err
}

func (c *Client) SaveNote(ctx context.Context, key string, value json.RawMessage, expiresAt *time.Time) error {
	body := models.NoteUpsert{Value: value, ExpiresAt: expiresAt}
	return c.do(ctx, http.MethodPut, "/internal/v1/notes/"+url.PathEscape(key), body, nil)
}

func (c *Client) Stats(ctx context.Context, chatID int64) ([]models.KindStat, error) {
	var res struct {
		Stats []models.KindStat `json:"stats"`
	}
	path := "/internal/v1/stats/effectiveness"
	if chatID != 0 {
		path += "?chat_id=" + strconv.FormatInt(chatID, 10)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res.Stats, err
}

func (c *Client) PhoneActivity(ctx context.Context, chatID int64) (models.PhoneActivity, error) {
	var res models.PhoneActivity
	err := c.do(ctx, http.MethodGet, "/internal/v1/phone/activity/"+strconv.FormatInt(chatID, 10), nil, &res)
	return res, err
}

func (c *Client) PhoneLink(ctx context.Context, chatID int64, since string) (models.PhoneLink, error) {
	var res models.PhoneLink
	err := c.do(ctx, http.MethodGet, "/internal/v1/phone/link/"+strconv.FormatInt(chatID, 10)+"?since="+url.QueryEscape(since), nil, &res)
	return res, err
}

func (c *Client) DaySnapshot(ctx context.Context, chatID int64) (models.DaySnapshot, error) {
	var res models.DaySnapshot
	err := c.do(ctx, http.MethodGet, "/internal/v1/day/"+strconv.FormatInt(chatID, 10), nil, &res)
	return res, err
}

func (c *Client) MarkEventStarted(ctx context.Context, chatID int64, in models.EventStartRequest) (models.EventRun, error) {
	var run models.EventRun
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/internal/v1/events/%d/start", chatID), in, &run)
	return run, err
}

func (c *Client) BotMessages(ctx context.Context, chatID int64) (models.BotMessages, error) {
	var res models.BotMessages
	err := c.do(ctx, http.MethodGet, "/internal/v1/own-messages/"+strconv.FormatInt(chatID, 10), nil, &res)
	return res, err
}

func (c *Client) Snooze(ctx context.Context, chatID int64, in models.SnoozeRequest) (models.Snooze, error) {
	var res models.Snooze
	err := c.do(ctx, http.MethodPost, "/internal/v1/snooze/"+strconv.FormatInt(chatID, 10), in, &res)
	return res, err
}

func (c *Client) SetOnce(ctx context.Context, chatID int64, in models.OnceRequest) (models.OnceTimes, error) {
	var res models.OnceTimes
	err := c.do(ctx, http.MethodPost, "/internal/v1/once/"+strconv.FormatInt(chatID, 10), in, &res)
	return res, err
}

// DayReport is the day report with its score for a local date (empty — today), as core builds it at night.
func (c *Client) DayReport(ctx context.Context, chatID int64, date string) (json.RawMessage, error) {
	var res json.RawMessage
	path := "/internal/v1/day-report/" + strconv.FormatInt(chatID, 10)
	if date != "" {
		path += "?date=" + url.QueryEscape(date)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res, err
}

// Interventions lists the latest messages the bot sent on its own, newest first.
func (c *Client) Interventions(ctx context.Context, chatID int64, limit int) ([]models.Intervention, error) {
	var res struct {
		Interventions []models.Intervention `json:"interventions"`
	}
	path := fmt.Sprintf("/api/v1/interventions?chat_id=%d&limit=%d", chatID, limit)
	err := c.do(ctx, http.MethodGet, path, nil, &res)
	return res.Interventions, err
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	return c.ask(ctx, c.http, method, path, body, out)
}

func (c *Client) ask(ctx context.Context, by *http.Client, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.send(by, req, out)
}

func (c *Client) send(by *http.Client, req *http.Request, out any) error {
	resp, err := by.Do(req)
	if err != nil {
		return fmt.Errorf("core request %s %s: %w", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read core response: %w", err)
	}
	if resp.StatusCode >= 300 {
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &envelope) == nil && envelope.Error.Message != "" {
			return &StatusError{Status: resp.StatusCode, Text: fmt.Sprintf("core %s: %s (%s)", resp.Status, envelope.Error.Message, envelope.Error.Code)}
		}
		return &StatusError{Status: resp.StatusCode, Text: fmt.Sprintf("core %s: %s", resp.Status, string(raw))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse core response: %w", err)
	}
	return nil
}

type StatusError struct {
	Status int
	Text   string
}

func (e *StatusError) Error() string { return e.Text }
