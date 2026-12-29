package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	creditsEvery   = 10 * time.Second
	creditsStale   = 4 * time.Second
	upstreamLimit  = 5 * time.Minute
	creditsTimeout = 50 * time.Second
	slowAnswer     = 45 * time.Second
	attemptLimit   = 100 * time.Second

	connectLimit    = 5 * time.Second
	connectPatience = 90 * time.Second
	reconnectAfter  = time.Second
	quietBeforePing = 15 * time.Second
	pingPatience    = 10 * time.Second
	lostMost        = 1
)

var errNoConnection = errors.New("нет соединения")

type limits struct {
	budget        float64
	reserve       float64
	windowReserve float64
}

type credits struct {
	Remaining    float64 `json:"remaining"`
	WindowUsed   float64 `json:"window_used"`
	WindowLimit  float64 `json:"window_limit"`
	WindowResets string  `json:"window_resets,omitempty"`
}

type gateway struct {
	upstream string
	key      string
	client   *http.Client
	limits   limits
	dry      bool

	mu       sync.Mutex
	cases    map[string]*Usage
	total    Usage
	before   credits
	last     credits
	checked  time.Time
	checking bool
	reason   string
	address  string
	server   *http.Server
	tape     *judgeTape
}

func newGateway(upstream, key string, l limits) *gateway {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: quietBeforePing, PingTimeout: pingPatience}
	return &gateway{
		upstream: strings.TrimRight(upstream, "/"),
		key:      key,
		limits:   l,
		cases:    map[string]*Usage{},
		client:   &http.Client{Timeout: upstreamLimit, Transport: transport},
	}
}

func (g *gateway) start(ctx context.Context) error {
	var first credits
	var err error
	if !g.dry {
		first, err = g.readCredits(ctx)
	}
	for retry := 0; err != nil && retry < 3 && ctx.Err() == nil; retry++ {
		time.Sleep(creditsEvery)
		first, err = g.readCredits(ctx)
	}
	if err != nil {
		return fmt.Errorf("остаток Token Pass не прочитан: %w", err)
	}
	g.before, g.last, g.checked = first, first, time.Now()
	if !g.dry {
		g.judge(first)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	g.address = "http://" + listener.Addr().String()
	g.server = &http.Server{Handler: g}
	go func() { _ = g.server.Serve(listener) }()
	if g.dry {
		return nil
	}
	go func() {
		ticker := time.NewTicker(creditsEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				g.refresh(ctx)
			}
		}
	}()
	return nil
}

func (g *gateway) close() {
	if g.server != nil {
		_ = g.server.Close()
	}
}

func (g *gateway) caseURL(id string) string { return g.address + "/case/" + id }

func (g *gateway) once(ctx context.Context, method, path string, body []byte) (*http.Response, []byte, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	connecting := time.AfterFunc(connectLimit, func() { cancel(errNoConnection) })
	defer connecting.Stop()
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connecting.Stop() }})
	req, err := http.NewRequestWithContext(traced, method, g.upstream+"/"+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Title", "activization-bot")
	resp, err := g.client.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			err = fmt.Errorf("%w: %v", cause, err)
		}
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	return resp, raw, nil
}

func (g *gateway) do(ctx context.Context, method, path string, body []byte) (*http.Response, []byte, int, error) {
	until, failures, lost := time.Now().Add(connectPatience), 0, 0
	for {
		started := time.Now()
		limited, cancel := context.WithTimeout(ctx, attemptLimit)
		resp, raw, err := g.once(limited, method, path, body)
		cancel()
		spent := time.Since(started)
		if err == nil {
			if spent > slowAnswer {
				fmt.Printf("модель отвечала %.0f с (%s, %d)\n", spent.Seconds(), path, resp.StatusCode)
			}
			return resp, raw, failures, nil
		}
		failures++
		if !errors.Is(err, errNoConnection) {
			lost++
		}
		fmt.Printf("нет ответа модели за %.0f с (%s): %s\n", spent.Seconds(), path, oneLine(err.Error(), 200))
		if ctx.Err() != nil || lost > lostMost || time.Now().After(until) {
			return nil, nil, failures, err
		}
		time.Sleep(reconnectAfter)
	}
}

func (g *gateway) readCredits(ctx context.Context) (credits, error) {
	ctx, cancel := context.WithTimeout(ctx, creditsTimeout)
	defer cancel()
	resp, raw, _, err := g.do(ctx, http.MethodGet, "credits", nil)
	if err != nil {
		return credits{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return credits{}, fmt.Errorf("credits: %d", resp.StatusCode)
	}
	var body struct {
		Pass *struct {
			Remaining json.RawMessage `json:"remaining"`
			Window    struct {
				Used     json.RawMessage `json:"used"`
				Limit    json.RawMessage `json:"limit"`
				ResetsAt string          `json:"resets_at"`
			} `json:"window"`
		} `json:"token_pass"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return credits{}, err
	}
	if body.Pass == nil {
		return credits{}, fmt.Errorf("в ответе нет token_pass")
	}
	remaining, err := number(body.Pass.Remaining)
	if err != nil {
		return credits{}, fmt.Errorf("token_pass.remaining: %w", err)
	}
	used, _ := number(body.Pass.Window.Used)
	limit, _ := number(body.Pass.Window.Limit)
	return credits{Remaining: remaining, WindowUsed: used, WindowLimit: limit, WindowResets: body.Pass.Window.ResetsAt}, nil
}

func number(raw json.RawMessage) (float64, error) {
	return strconv.ParseFloat(strings.Trim(string(raw), `"`), 64)
}

func (g *gateway) judge(now credits) {
	switch spent := max(g.before.Remaining-now.Remaining, g.total.CostUSD); {
	case g.reason != "":
	case spent >= g.limits.budget:
		g.reason = fmt.Sprintf("предел расхода прогона: потрачено %.4f из %.4f", spent, g.limits.budget)
	case now.Remaining <= g.limits.reserve:
		g.reason = fmt.Sprintf("в Token Pass осталось %.4f, неприкосновенный остаток %.4f", now.Remaining, g.limits.reserve)
	case now.WindowLimit > 0 && now.WindowLimit-now.WindowUsed <= g.limits.windowReserve:
		g.reason = fmt.Sprintf("5-часовое окно: занято %.3f из %.3f, запас для живого бота %.3f, окно сменится %s", now.WindowUsed, now.WindowLimit, g.limits.windowReserve, now.WindowResets)
	}
}

func (g *gateway) refresh(ctx context.Context) {
	g.mu.Lock()
	if g.checking {
		g.mu.Unlock()
		return
	}
	g.checking = true
	g.mu.Unlock()
	now, err := g.readCredits(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checking = false
	if err != nil {
		return
	}
	g.last, g.checked = now, time.Now()
	g.judge(now)
}

func (g *gateway) stopped() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reason
}

func (g *gateway) spent() (before, after credits, total Usage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.before, g.last, g.total
}

func (g *gateway) usageOf(id string) Usage {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out Usage
	if u := g.cases[id]; u != nil {
		out.add(*u)
	}
	return out
}

func (g *gateway) count(id string, u Usage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cases[id] == nil {
		g.cases[id] = &Usage{}
	}
	g.cases[id].add(u)
	g.total.add(u)
	if !g.dry {
		g.judge(g.last)
	}
}

func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, "/case/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, rest, _ := strings.Cut(rest, "/")
	if rest == "usage" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.usageOf(id))
		return
	}
	path, ok := strings.CutPrefix(rest, "v1/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	if reason := g.stopped(); reason != "" {
		g.count(id, Usage{Refused: map[string]int{"limit": 1}})
		answerError(w, http.StatusPaymentRequired, reason)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		answerError(w, http.StatusBadRequest, err.Error())
		return
	}
	if g.dry {
		g.count(id, Usage{ModelCalls: 1, Models: map[string]int{"без модели": 1}})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(canned(body))
		return
	}
	resp, raw, failures, err := g.do(r.Context(), r.Method, path, body)
	if failures > 0 {
		g.count(id, Usage{Refused: map[string]int{"network": failures}})
	}
	if err != nil {
		answerError(w, http.StatusBadGateway, err.Error())
		return
	}
	g.count(id, measure(resp.StatusCode, raw))
	g.tape.keep(id, body, raw)
	for _, name := range []string{"Content-Type", "Retry-After"} {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(raw)
	g.mu.Lock()
	stale := time.Since(g.checked) > creditsStale
	g.mu.Unlock()
	if stale {
		go g.refresh(context.Background())
	}
}

const cannedReply = "Стенд без модели: это ответ-заглушка."

func canned(request []byte) []byte {
	var asked struct {
		Format json.RawMessage `json:"response_format"`
	}
	_ = json.Unmarshal(request, &asked)
	content := cannedReply
	if len(asked.Format) > 0 {
		content = `{"done":true,"asks_back":false,"missing":""}`
	}
	raw, _ := json.Marshal(map[string]any{
		"model":   "dry",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": content}}},
		"usage":   map[string]any{"prompt_tokens": 0, "completion_tokens": 0},
	})
	return raw
}

func answerError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message}})
}

func measure(status int, raw []byte) Usage {
	if status != http.StatusOK {
		return Usage{Refused: map[string]int{strconv.Itoa(status): 1}}
	}
	var body struct {
		Model string `json:"model"`
		Usage struct {
			PromptTokens     int     `json:"prompt_tokens"`
			CompletionTokens int     `json:"completion_tokens"`
			Cost             float64 `json:"cost"`
			PromptDetails    struct {
				Cached int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionDetails struct {
				Reasoning int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(raw, &body)
	u := Usage{
		ModelCalls: 1, PromptTokens: body.Usage.PromptTokens, CompletionTokens: body.Usage.CompletionTokens,
		CachedTokens: body.Usage.PromptDetails.Cached, ReasoningTokens: body.Usage.CompletionDetails.Reasoning, CostUSD: body.Usage.Cost,
	}
	if body.Model != "" {
		u.Models = map[string]int{body.Model: 1}
	}
	return u
}
