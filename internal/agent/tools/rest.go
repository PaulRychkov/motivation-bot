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
	name string
	base string
	http *http.Client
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
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("сервис %s недоступен: %w", c.name, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", c.name, err)
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s %s: %s", c.name, method, path, strings.TrimSpace(string(raw)))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage(`{"status":"ok"}`), nil
	}
	return raw, nil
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
