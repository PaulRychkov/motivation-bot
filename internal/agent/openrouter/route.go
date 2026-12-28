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
	requestTimeout  = 120 * time.Second
	connectTimeout  = 5 * time.Second
	connectPatience = 90 * time.Second
	reconnectAfter  = time.Second
	quietBeforePing = 15 * time.Second
	pingPatience    = 10 * time.Second
)

var errNoConnection = errors.New("нет связи со шлюзом модели")

func watched() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: quietBeforePing, PingTimeout: pingPatience}
	return &http.Client{Timeout: requestTimeout, Transport: transport}
}

func (c *Client) close(model string, wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed == nil {
		c.closed = map[string]time.Time{}
	}
	c.closed[model] = time.Now().Add(wait)
}

func (c *Client) open(models []string) (string, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	best, shortest := models[0], time.Duration(-1)
	for _, model := range models {
		if wait := max(0, time.Until(c.closed[model])); shortest < 0 || wait < shortest {
			best, shortest = model, wait
		}
	}
	return best, shortest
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

func (c *Client) send(ctx context.Context, body []byte) (int, []byte, time.Duration, error) {
	for until := time.Now().Add(c.ConnectPatience); ; {
		status, raw, again, err := c.sendOnce(ctx, body)
		if !errors.Is(err, errNoConnection) || time.Now().After(until) || !pause(ctx, reconnectAfter) {
			return status, raw, again, err
		}
	}
}

func (c *Client) sendOnce(ctx context.Context, body []byte) (int, []byte, time.Duration, error) {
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
	resp, err := c.http.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); errors.Is(cause, errNoConnection) {
			err = cause
		}
		return 0, nil, 0, fmt.Errorf("openrouter request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("read openrouter response: %w", err)
	}
	return resp.StatusCode, raw, retryAfter(resp.Header.Get("Retry-After"), time.Now()), nil
}
