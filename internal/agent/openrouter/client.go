package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
	// ReasoningEffort, when set ("none", "low", ...), is sent as reasoning.effort with every request that sets
	// no reasoning options of its own.
	ReasoningEffort string
	// RetryDelays are the waits before repeating a request the gateway shed with 429 or 5xx.
	RetryDelays []time.Duration
	Interchangeable []string

	mu     sync.Mutex
	closed map[string]time.Time
}

const (
	longestWait    = 90 * time.Second
	unavailableFor = 30 * time.Minute
)

var unavailableRe = regexp.MustCompile(`(?i)"type"\s*:\s*"model_|model[^"]{0,80}\bnot (?:available|found)`)

func unavailable(status int, body []byte) bool {
	return (status == http.StatusForbidden || status == http.StatusNotFound) && unavailableRe.Match(body)
}

func New(apiKey, baseURL string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: baseURL,
		http:    &http.Client{Timeout: 120 * time.Second},

		RetryDelays: []time.Duration{1500 * time.Millisecond, 5 * time.Second, 12 * time.Second, 25 * time.Second},
	}
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`

	// Reasoning is the model's thinking when the gateway returns it apart from the answer ("reasoning" or
	// "reasoning_content"). It is never sent back.
	Reasoning string `json:"-"`
	// FinishReason is why the model stopped ("stop", "length", "tool_calls"). It is never sent back.
	FinishReason string `json:"-"`

	Images   []string `json:"-"`
	Usage    Usage    `json:"-"`
	Model    string   `json:"-"`
	Attempts int      `json:"-"`
}

type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	ReasoningTokens  int     `json:"reasoning_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

func (u Usage) Plus(o Usage) Usage {
	return Usage{
		PromptTokens:     u.PromptTokens + o.PromptTokens,
		CompletionTokens: u.CompletionTokens + o.CompletionTokens,
		CachedTokens:     u.CachedTokens + o.CachedTokens,
		ReasoningTokens:  u.ReasoningTokens + o.ReasoningTokens,
		CostUSD:          u.CostUSD + o.CostUSD,
	}
}

type contentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *contentImage `json:"image_url,omitempty"`
}

type contentImage struct {
	URL string `json:"url"`
}

func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message
	if len(m.Images) == 0 {
		return json.Marshal(plain(m))
	}
	parts := make([]contentPart, 0, len(m.Images)+1)
	if m.Content != "" {
		parts = append(parts, contentPart{Type: "text", Text: m.Content})
	}
	for _, url := range m.Images {
		parts = append(parts, contentPart{Type: "image_url", ImageURL: &contentImage{URL: url}})
	}
	return json.Marshal(struct {
		Role    string        `json:"role"`
		Content []contentPart `json:"content"`
	}{m.Role, parts})
}

// ReasoningOptions is the gateway's reasoning control (AI Gateway, OpenRouter).
type ReasoningOptions struct {
	Effort  string `json:"effort,omitempty"`
	Exclude bool   `json:"exclude,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type ChatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature *float64  `json:"temperature,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Stream      bool      `json:"stream,omitempty"`
	Tools       []Tool    `json:"tools,omitempty"`
	ToolChoice  any       `json:"tool_choice,omitempty"`
	// Reasoning is sent only when set: not every model accepts it.
	Reasoning *ReasoningOptions `json:"reasoning,omitempty"`
}

func Float(v float64) *float64 { return &v }

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Model string   `json:"model"`
	Usage rawUsage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type rawUsage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Cost             float64 `json:"cost"`
	PromptDetails    struct {
		Cached int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		Reasoning int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u rawUsage) usage() Usage {
	return Usage{
		PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, CostUSD: u.Cost,
		CachedTokens: u.PromptDetails.Cached, ReasoningTokens: u.CompletionDetails.Reasoning,
	}
}

const (
	finishedByLimit = "length"
	effortLow       = "low"
	effortNone      = "none"
)

func (m Message) CutOff() bool { return m.FinishReason == finishedByLimit }

func (c *Client) Chat(ctx context.Context, in ChatRequest) (Message, error) {
	in.Stream = false
	if in.Reasoning == nil && c.ReasoningEffort != "" {
		in.Reasoning = &ReasoningOptions{Effort: c.ReasoningEffort}
	}
	msg, err := c.once(ctx, in)
	if err != nil || !msg.CutOff() {
		return msg, err
	}
	effort := effortLow
	if in.Reasoning != nil && in.Reasoning.Effort == effortLow {
		effort = effortNone
	}
	in.Reasoning = &ReasoningOptions{Effort: effort}
	again, err := c.once(ctx, in)
	if err != nil {
		return msg, nil
	}
	again.Usage = again.Usage.Plus(msg.Usage)
	again.Attempts += msg.Attempts
	return again, nil
}

func (c *Client) once(ctx context.Context, in ChatRequest) (Message, error) {
	model, status, raw, attempts, err := c.sendRetrying(ctx, in)
	failed := Message{Attempts: attempts}
	if err != nil {
		return failed, err
	}
	if status != http.StatusOK {
		return failed, &HTTPError{Status: status, Body: truncate(string(raw), 500)}
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return failed, fmt.Errorf("parse openrouter response: %w (%s)", err, truncate(string(raw), 300))
	}
	if cr.Error != nil {
		return failed, fmt.Errorf("openrouter: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return failed, fmt.Errorf("openrouter: пустой ответ")
	}
	msg := cr.Choices[0].Message
	msg.FinishReason = cr.Choices[0].FinishReason
	msg.Usage, msg.Model, msg.Attempts = cr.Usage.usage(), cr.Model, attempts
	if msg.Model == "" {
		msg.Model = model
	}
	if msg.Role == "" {
		msg.Role = "assistant"
	}
	if !msg.CutOff() && len(in.Tools) == 0 && len(msg.ToolCalls) == 0 && strings.TrimSpace(msg.Content) == "" && strings.TrimSpace(msg.Reasoning) != "" {
		// The answer came as "reasoning" with an empty content (AI Gateway with reasoning models). A request
		// with tools leaves this to the caller, which may find a tool call in it.
		msg.Content = AnswerFromReasoning(msg.Reasoning)
	}
	return msg, nil
}

func (c *Client) sendRetrying(ctx context.Context, in ChatRequest) (string, int, []byte, int, error) {
	options := c.options(in)
	for attempt := 0; ; attempt++ {
		in.Model, _ = c.open(options)
		body, err := json.Marshal(in)
		if err != nil {
			return in.Model, 0, nil, attempt, fmt.Errorf("marshal chat request: %w", err)
		}
		status, raw, retryAfter, err := c.send(ctx, body)
		if err != nil {
			return in.Model, 0, nil, attempt + 1, err
		}
		gone := unavailable(status, raw)
		if (status != http.StatusTooManyRequests && status < 500 && !gone) || attempt >= len(c.RetryDelays) {
			return in.Model, status, raw, attempt + 1, nil
		}
		wait := max(c.RetryDelays[attempt], retryAfter)
		if gone {
			wait = unavailableFor
		}
		if gone || status == http.StatusTooManyRequests {
			c.close(in.Model, wait)
			_, wait = c.open(options)
		}
		if deadline, ok := ctx.Deadline(); wait > longestWait || (ok && time.Until(deadline) <= wait) {
			return in.Model, status, raw, attempt + 1, nil
		}
		select {
		case <-ctx.Done():
			return in.Model, 0, nil, attempt + 1, ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (c *Client) options(in ChatRequest) []string {
	withImages := slices.ContainsFunc(in.Messages, func(m Message) bool { return len(m.Images) > 0 })
	if withImages || !slices.Contains(c.Interchangeable, in.Model) {
		return []string{in.Model}
	}
	return append([]string{in.Model}, c.Interchangeable...)
}

func (c *Client) close(model string, wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed == nil {
		c.closed = map[string]time.Time{}
	}
	c.closed[model] = time.Now().Add(wait)
}

func (c *Client) open(options []string) (string, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	best, shortest := options[0], max(0, time.Until(c.closed[options[0]]))
	for _, model := range options[1:] {
		if wait := max(0, time.Until(c.closed[model])); wait < shortest {
			best, shortest = model, wait
		}
	}
	return best, shortest
}

func (c *Client) send(ctx context.Context, body []byte) (int, []byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return 0, nil, 0, fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", "activization-bot")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("openrouter request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("read openrouter response: %w", err)
	}
	return resp.StatusCode, raw, retryAfter(resp.Header.Get("Retry-After"), time.Now()), nil
}

func retryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(header); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// HTTPError is a non-200 answer of the gateway.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("openrouter %d %s: %s", e.Status, http.StatusText(e.Status), e.Body)
}

// UnmarshalJSON accepts the shapes providers send: content as a string, null or a list of parts.
func (m *Message) UnmarshalJSON(b []byte) error {
	var raw struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ToolCalls        []ToolCall      `json:"tool_calls"`
		ToolCallID       string          `json:"tool_call_id"`
		Reasoning        json.RawMessage `json:"reasoning"`
		ReasoningContent json.RawMessage `json:"reasoning_content"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m.Role, m.ToolCalls, m.ToolCallID = raw.Role, raw.ToolCalls, raw.ToolCallID
	m.Content = contentText(raw.Content)
	m.Reasoning = contentText(raw.Reasoning)
	if m.Reasoning == "" {
		m.Reasoning = contentText(raw.ReasoningContent)
	}
	return nil
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		for _, p := range parts {
			if p.Text != "" && (p.Type == "" || p.Type == "text" || p.Type == "output_text") {
				out = append(out, p.Text)
			}
		}
		return strings.Join(out, "")
	}
	return string(raw)
}

// UnmarshalJSON accepts arguments as a JSON string (the standard) or as an object (some providers).
func (f *ToolCallFunction) UnmarshalJSON(b []byte) error {
	var raw struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	f.Name = raw.Name
	switch {
	case len(raw.Arguments) == 0 || string(raw.Arguments) == "null":
		f.Arguments = "{}"
	default:
		var s string
		if json.Unmarshal(raw.Arguments, &s) == nil {
			f.Arguments = s
		} else {
			f.Arguments = string(raw.Arguments)
		}
	}
	return nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

var (
	cyrillicRe     = regexp.MustCompile(`\p{Cyrillic}`)
	answerMarkerRe = regexp.MustCompile(`(?i)(?:^|\n)\s*(?:\*\*)?(?:итоговый ответ|окончательный ответ|ответ пользователю|ответ|final answer|answer)(?:\*\*)?\s*[:：]\s*`)
)

// AnswerFromReasoning picks the answer out of a model's reasoning text, for a reply that came with an empty content.
// It takes what follows the last "Ответ:"/"Answer:" marker if there is one, otherwise the closing part written in
// Russian (the reply language), otherwise the whole text.
func AnswerFromReasoning(r string) string {
	if i := strings.Index(r, "</think>"); i >= 0 {
		r = r[i+len("</think>"):]
	}
	r = strings.TrimSpace(r)
	if locs := answerMarkerRe.FindAllStringIndex(r, -1); len(locs) > 0 {
		if tail := strings.TrimSpace(r[locs[len(locs)-1][1]:]); tail != "" {
			return strings.Trim(tail, `"«»`)
		}
	}
	paras := strings.Split(r, "\n\n")
	if len(paras) > 1 && cyrillicRe.MatchString(r) {
		// Keep the trailing run of paragraphs that are in Russian: the thinking before it is usually English.
		start := len(paras)
		for start > 0 && cyrillicRe.MatchString(paras[start-1]) {
			start--
		}
		if start < len(paras) && start > 0 {
			return strings.TrimSpace(strings.Join(paras[start:], "\n\n"))
		}
	}
	return r
}
