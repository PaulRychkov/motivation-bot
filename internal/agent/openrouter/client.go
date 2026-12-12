package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

func New(apiKey, baseURL string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: baseURL,
		http:    &http.Client{Timeout: 120 * time.Second},
	}
}

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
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
}

func Float(v float64) *float64 { return &v }

type chatResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) Chat(ctx context.Context, in ChatRequest) (Message, error) {
	in.Stream = false
	body, err := json.Marshal(in)
	if err != nil {
		return Message{}, fmt.Errorf("marshal chat request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", "activization-bot")

	status, raw, err := c.send(req, body)
	if err != nil {
		return Message{}, err
	}
	if status == http.StatusTooManyRequests || status >= 500 {
		// One quick retry: gateways shed load with 429 and 5xx that pass in a moment.
		select {
		case <-ctx.Done():
			return Message{}, ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
		retry, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
		retry.Header = req.Header.Clone()
		if status, raw, err = c.send(retry, body); err != nil {
			return Message{}, err
		}
	}
	if status != http.StatusOK {
		return Message{}, &HTTPError{Status: status, Body: truncate(string(raw), 500)}
	}
	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return Message{}, fmt.Errorf("parse openrouter response: %w (%s)", err, truncate(string(raw), 300))
	}
	if cr.Error != nil {
		return Message{}, fmt.Errorf("openrouter: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return Message{}, fmt.Errorf("openrouter: пустой ответ")
	}
	msg := cr.Choices[0].Message
	if msg.Role == "" {
		msg.Role = "assistant"
	}
	return msg, nil
}

func (c *Client) send(req *http.Request, _ []byte) (int, []byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("openrouter request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("read openrouter response: %w", err)
	}
	return resp.StatusCode, raw, nil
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
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCalls  []ToolCall      `json:"tool_calls"`
		ToolCallID string          `json:"tool_call_id"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	m.Role, m.ToolCalls, m.ToolCallID = raw.Role, raw.ToolCalls, raw.ToolCallID
	m.Content = contentText(raw.Content)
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
