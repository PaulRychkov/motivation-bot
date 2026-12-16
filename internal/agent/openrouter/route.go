package openrouter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"time"
)

const (
	requestTimeout = 120 * time.Second
	connectTimeout = 12 * time.Second
	routeRest      = time.Minute
)

var errNoConnection = errors.New("нет связи со шлюзом модели")

type route struct {
	name string
	http *http.Client
}

type path struct {
	route int
	model string
}

func routesTo(baseURL string) []route {
	direct := http.DefaultTransport.(*http.Transport).Clone()
	direct.Proxy = nil
	plain := route{name: "direct", http: &http.Client{Timeout: requestTimeout, Transport: direct}}
	req, err := http.NewRequest(http.MethodPost, baseURL, nil)
	if err != nil {
		return []route{plain}
	}
	if proxy, err := http.ProxyFromEnvironment(req); err != nil || proxy == nil {
		return []route{plain}
	}
	return []route{{name: "proxy", http: &http.Client{Timeout: requestTimeout}}, plain}
}

func modelKey(model string) string { return "model " + model }

func (c *Client) routeKey(i int) string { return "route " + c.routes[i].name }

func (c *Client) regionKey(p path) string { return c.routeKey(p.route) + " " + p.model }

func (c *Client) close(key string, wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed == nil {
		c.closed = map[string]time.Time{}
	}
	c.closed[key] = time.Now().Add(wait)
}

func (c *Client) open(models []string) (path, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	best, shortest := path{model: models[0]}, time.Duration(-1)
	for _, model := range models {
		for i := range c.routes {
			p, wait := path{route: i, model: model}, time.Duration(0)
			for _, key := range []string{modelKey(model), c.routeKey(i), c.regionKey(p)} {
				wait = max(wait, time.Until(c.closed[key]))
			}
			if shortest < 0 || wait < shortest {
				best, shortest = p, wait
			}
		}
	}
	return best, shortest
}

func (c *Client) rest(delay time.Duration) time.Duration {
	if len(c.routes) > 1 {
		return c.RouteRest
	}
	return delay
}

func pause(ctx context.Context, wait time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case <-time.After(wait):
		return true
	}
}

func (c *Client) send(ctx context.Context, r route, body []byte) (int, []byte, time.Duration, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	connecting := time.AfterFunc(c.ConnectTimeout, func() { cancel(errNoConnection) })
	defer connecting.Stop()
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connecting.Stop() }})
	req, err := http.NewRequestWithContext(traced, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return 0, nil, 0, fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", "activization-bot")
	resp, err := r.http.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); errors.Is(cause, errNoConnection) {
			err = cause
		}
		return 0, nil, 0, fmt.Errorf("openrouter request (%s): %w", r.name, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("read openrouter response (%s): %w", r.name, err)
	}
	return resp.StatusCode, raw, retryAfter(resp.Header.Get("Retry-After"), time.Now()), nil
}
