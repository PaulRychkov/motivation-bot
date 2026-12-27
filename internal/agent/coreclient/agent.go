package coreclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const attachmentLimit = 16 << 20

func (c *Client) StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error) {
	var out models.AgentRun
	err := c.do(ctx, http.MethodPost, "/internal/v1/runs", run, &out)
	return out, err
}

func (c *Client) AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) error {
	return c.do(ctx, http.MethodPost, "/internal/v1/runs/"+runID.String()+"/steps", step, nil)
}

func (c *Client) FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) error {
	return c.do(ctx, http.MethodPost, "/internal/v1/runs/"+runID.String()+"/finish", in, nil)
}

func (c *Client) SendMessage(ctx context.Context, chatID int64, channel string, in models.OutgoingMessage) (models.DialogMessage, error) {
	var out models.DialogMessage
	path := fmt.Sprintf("/internal/v1/messages/%d?channel=%s", chatID, url.QueryEscape(channel))
	err := c.do(ctx, http.MethodPost, path, in, &out)
	return out, err
}

func (c *Client) EditMessage(ctx context.Context, chatID int64, ref, text string) (models.DialogMessage, error) {
	var out models.DialogMessage
	path := fmt.Sprintf("/internal/v1/messages/%d/%s", chatID, url.PathEscape(ref))
	err := c.do(ctx, http.MethodPatch, path, map[string]any{"text": text}, &out)
	return out, err
}

func (c *Client) DeleteMessage(ctx context.Context, chatID int64, ref string) (models.DialogMessage, error) {
	var out models.DialogMessage
	err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/internal/v1/messages/%d/%s", chatID, url.PathEscape(ref)), nil, &out)
	return out, err
}

func setMoment(q url.Values, name string, at time.Time) {
	if !at.IsZero() {
		q.Set(name, at.UTC().Format(time.RFC3339Nano))
	}
}

func (c *Client) SearchDialog(ctx context.Context, chatID int64, in models.DialogQuery) ([]models.DialogMessage, error) {
	q := url.Values{}
	setMoment(q, "from", in.From)
	setMoment(q, "to", in.To)
	setMoment(q, "before", in.Before)
	if in.Text != "" {
		q.Set("text", in.Text)
	}
	if in.Limit > 0 {
		q.Set("limit", strconv.Itoa(in.Limit))
	}
	var res struct {
		Messages []models.DialogMessage `json:"messages"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/messages/%d?%s", chatID, q.Encode()), nil, &res)
	return res.Messages, err
}

func (c *Client) Journal(ctx context.Context, chatID int64, in models.JournalQuery) (models.Journal, error) {
	q := url.Values{}
	if in.Date != "" {
		q.Set("date", in.Date)
	}
	setMoment(q, "from", in.From)
	setMoment(q, "to", in.To)
	if len(in.Kinds) > 0 {
		q.Set("kinds", strings.Join(in.Kinds, ","))
	}
	if in.LeastMinutes > 0 {
		q.Set("least_minutes", strconv.Itoa(in.LeastMinutes))
	}
	if in.Last > 0 {
		q.Set("last", strconv.Itoa(in.Last))
	}
	var out models.Journal
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/journal/%d?%s", chatID, q.Encode()), nil, &out)
	return out, err
}

func (c *Client) OpenForm(ctx context.Context, chatID int64, channel string, in models.FormOpening) (models.FormCard, error) {
	var out models.FormCard
	err := c.ask(ctx, c.patient, http.MethodPost, fmt.Sprintf("/internal/v1/forms/%d?channel=%s", chatID, url.QueryEscape(channel)), in, &out)
	return out, err
}

func (c *Client) PressForm(ctx context.Context, chatID int64, channel, id, act string) (models.FormCard, error) {
	var out models.FormCard
	path := fmt.Sprintf("/internal/v1/forms/%d/%s/press?channel=%s", chatID, url.PathEscape(id), url.QueryEscape(channel))
	err := c.do(ctx, http.MethodPost, path, map[string]any{"act": act}, &out)
	return out, err
}

func (c *Client) SaveAttachment(ctx context.Context, chatID int64, mime string, body []byte) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/internal/v1/attachments/%d", c.base, chatID), bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", mime)
	var saved models.Attachment
	if err := c.send(c.http, req, &saved); err != nil {
		return "", err
	}
	return saved.ID.String(), nil
}

func (c *Client) Attachment(ctx context.Context, id string) (string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/internal/v1/attachments/"+url.PathEscape(id), nil)
	if err != nil {
		return "", nil, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("core attachment: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("core attachment: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, attachmentLimit))
	if err != nil {
		return "", nil, fmt.Errorf("read attachment: %w", err)
	}
	return resp.Header.Get("Content-Type"), body, nil
}

func (c *Client) ReviseMeal(ctx context.Context, chatID int64, in models.MealRevise) (models.MealRevision, error) {
	var out models.MealRevision
	err := c.ask(ctx, c.patient, http.MethodPost, fmt.Sprintf("/internal/v1/meals/%d/revise", chatID), in, &out)
	return out, err
}

func (c *Client) DraftMeal(ctx context.Context, chatID int64, in models.FormOpening) (models.MealDraft, error) {
	var out models.MealDraft
	err := c.ask(ctx, c.patient, http.MethodPost, fmt.Sprintf("/internal/v1/meals/%d/draft", chatID), in, &out)
	return out, err
}

func (c *Client) SaveWorkout(ctx context.Context, chatID int64, in models.WorkoutTold) (models.WorkoutSaved, error) {
	var out models.WorkoutSaved
	err := c.ask(ctx, c.patient, http.MethodPost, fmt.Sprintf("/internal/v1/workouts/%d", chatID), in, &out)
	return out, err
}

func (c *Client) MoveWorkout(ctx context.Context, chatID int64, in models.WorkoutMove) (models.WorkoutSaved, error) {
	var out models.WorkoutSaved
	err := c.ask(ctx, c.patient, http.MethodPost, fmt.Sprintf("/internal/v1/workouts/%d/move", chatID), in, &out)
	return out, err
}

func (c *Client) OpenEstimate(ctx context.Context, chatID int64, record string) (models.OpenEstimate, bool, error) {
	var out struct {
		Found    bool                `json:"found"`
		Estimate models.OpenEstimate `json:"estimate"`
	}
	path := fmt.Sprintf("/internal/v1/estimates/%d/open", chatID)
	if record != "" {
		path += "?record=" + url.QueryEscape(record)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out.Estimate, out.Found, err
}
