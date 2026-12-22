package tools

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

// RestBase turns an MCP endpoint of a sibling service (http://host:8081/mcp) into the base URL of its REST API
// (http://host:8081). The REST API sits on the same router as MCP, so it is reachable wherever MCP is.
func RestBase(mcpURL, fallback string) string {
	u := strings.TrimRight(strings.TrimSpace(mcpURL), "/")
	if u == "" {
		return strings.TrimRight(fallback, "/")
	}
	return strings.TrimSuffix(u, "/mcp")
}

type restClient struct {
	name  string
	base  string
	token string
	http  *http.Client
}

func newRestClient(name, base string) *restClient {
	return &restClient{name: name, base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *restClient) do(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	if c.base == "" {
		return nil, fmt.Errorf("сервис %s не настроен", c.name)
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshal body: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("сервис %s недоступен: %w", c.name, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", c.name, err)
	}
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("сервис %s недоступен (ответ %d)", c.name, resp.StatusCode)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s отклонил запрос (%d): %s", c.name, resp.StatusCode, errorText(raw))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage(`{"status":"ok"}`), nil
	}
	return raw, nil
}

// errorText pulls the message out of an error body ({"error":...} or {"message":...}), or returns it trimmed.
func errorText(raw []byte) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"error", "message", "detail"} {
			switch v := obj[k].(type) {
			case string:
				if v != "" {
					return v
				}
			case map[string]any:
				if m, ok := v["message"].(string); ok && m != "" {
					return m
				}
			}
		}
	}
	text := strings.TrimSpace(string(raw))
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300]) + "…"
	}
	return text
}

// getObject reads a JSON object, so a patch can be merged into it before a full-replace PUT.
func (c *restClient) getObject(ctx context.Context, path string) (map[string]any, error) {
	raw, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("parse %s %s: %w", c.name, path, err)
	}
	return obj, nil
}

// patchArgs decodes tool arguments into a patch: only the allowed keys the model actually passed, null kept as null.
func patchArgs(args json.RawMessage, allowed []string) (map[string]any, error) {
	var in map[string]any
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("невалидные аргументы: %w", err)
		}
	}
	out := map[string]any{}
	for _, k := range allowed {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func decodeArgs(args json.RawMessage, out any) error {
	if len(bytes.TrimSpace(args)) == 0 {
		return nil
	}
	if err := json.Unmarshal(args, out); err != nil {
		return fmt.Errorf("невалидные аргументы: %w", err)
	}
	return nil
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func prop(typ any, description string) map[string]any {
	p := map[string]any{"type": typ}
	if description != "" {
		p["description"] = description
	}
	return p
}
