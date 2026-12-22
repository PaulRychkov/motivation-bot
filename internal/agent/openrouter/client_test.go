package openrouter

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChatSendsToolsAndParsesToolCalls(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Errorf("auth = %s", auth)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{"message":{
				"role":"assistant",
				"content":"",
				"tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_profile","arguments":"{\"chat_id\":42}"}}]
			}}]
		}`))
	}))
	defer srv.Close()

	c := New("test-key", srv.URL)
	msg, err := c.Chat(context.Background(), ChatRequest{
		Model:    "z-ai/glm-5.3-flash",
		Messages: []Message{{Role: "user", Content: "привет"}},
		Tools: []Tool{{
			Type:     "function",
			Function: ToolFunction{Name: "get_profile", Parameters: map[string]any{"type": "object"}},
		}},
		ToolChoice: "auto",
	})
	if err != nil {
		t.Fatal(err)
	}

	if tools, ok := gotBody["tools"].([]any); !ok || len(tools) != 1 {
		t.Errorf("tools не переданы в запрос: %v", gotBody["tools"])
	}
	if gotBody["tool_choice"] != "auto" {
		t.Errorf("tool_choice = %v", gotBody["tool_choice"])
	}

	if len(msg.ToolCalls) != 1 {
		t.Fatalf("tool_calls = %d, ожидался 1", len(msg.ToolCalls))
	}
	tc := msg.ToolCalls[0]
	if tc.ID != "call_1" || tc.Function.Name != "get_profile" {
		t.Errorf("tool call распарсен неверно: %+v", tc)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
		t.Fatalf("arguments не парсятся: %v", err)
	}
	if args["chat_id"] != float64(42) {
		t.Errorf("args = %v", args)
	}
}

func TestChatPlainText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"готово"}}]}`))
	}))
	defer srv.Close()

	c := New("k", srv.URL)
	msg, err := c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "готово" || len(msg.ToolCalls) != 0 {
		t.Errorf("msg = %+v", msg)
	}
}

func TestChatAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer srv.Close()

	c := New("k", srv.URL)
	c.RetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	if _, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err == nil {
		t.Fatal("ожидалась ошибка при 429")
	}
}

func TestChatInBodyError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"message":"провайдер упал"}}`))
	}))
	defer srv.Close()

	c := New("k", srv.URL)
	if _, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err == nil {
		t.Fatal("ожидалась ошибка из тела ответа")
	}
}

func TestChatRetriesOnceOnOverload(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	msg, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil || msg.Content != "ок" || calls != 2 || msg.Attempts != 2 {
		t.Fatalf("msg=%+v err=%v calls=%d", msg, err, calls)
	}
}

func TestChatKeepsRetryingWithinTheDeadline(t *testing.T) {
	calls, after := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 4 {
			w.Header().Set("Retry-After", after)
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.RetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	if msg, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err != nil || msg.Content != "ок" || calls != 4 || msg.Attempts != 4 {
		t.Fatalf("msg=%+v err=%v calls=%d", msg, err, calls)
	}

	calls, after = 0, "20"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := c.Chat(ctx, ChatRequest{Model: "m"}); err == nil || calls != 1 || time.Since(started) > 2*time.Second {
		t.Fatalf("a wait longer than the time left is pointless: err=%v calls=%d", err, calls)
	}
}

func TestTheOtherModelAnswersWhileOneIsOverItsLimit(t *testing.T) {
	var asked []string
	limited := map[string]bool{"main": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		asked = append(asked, in.Model)
		if limited[in.Model] {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.Interchangeable = []string{"main", "spare"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for range 2 {
		msg, err := c.Chat(ctx, ChatRequest{Model: "main"})
		if err != nil || msg.Content != "ок" || msg.Model != "spare" {
			t.Fatalf("msg=%+v err=%v", msg, err)
		}
	}
	if !slices.Equal(asked, []string{"main", "spare", "spare"}) {
		t.Errorf("asked %v: a model over its limit is left alone until the time the gateway named", asked)
	}
	c.close(modelKey("main"), 0)
	limited["main"] = false
	if msg, err := c.Chat(ctx, ChatRequest{Model: "main"}); err != nil || msg.Model != "main" {
		t.Errorf("the model must return when its limit is over: %+v %v", msg, err)
	}
	limited["main"], limited["spare"] = true, true
	started := time.Now()
	if _, err := c.Chat(ctx, ChatRequest{Model: "main"}); err == nil || time.Since(started) > 2*time.Second {
		t.Errorf("both are limited for longer than the time left: %v", err)
	}
}

func TestTheOtherModelAnswersWhileOneIsClosedForTheRegion(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		asked = append(asked, in.Model)
		if in.Model == "spare" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"message":"spare is not available in your region","type":"model_unavailable_in_region"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.Interchangeable = []string{"main", "spare"}
	for range 2 {
		if msg, err := c.Chat(context.Background(), ChatRequest{Model: "spare"}); err != nil || msg.Model != "main" {
			t.Fatalf("msg=%+v err=%v", msg, err)
		}
	}
	if !slices.Equal(asked, []string{"spare", "main", "main"}) {
		t.Errorf("asked %v: a closed model is not asked again at once", asked)
	}
	photo := ChatRequest{Model: "spare", Messages: []Message{{Role: "user", Images: []string{"data:,"}}}}
	if _, err := c.Chat(context.Background(), photo); err == nil || asked[len(asked)-1] != "spare" {
		t.Errorf("a photo goes only to the model that can see: asked %v, err %v", asked, err)
	}
}

func TestASpentLimitSaysWhenItComesBack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "9870")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	_, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	var refused *HTTPError
	if !errors.As(err, &refused) || refused.Again < 9860*time.Second || refused.Again > 9870*time.Second {
		t.Fatalf("err = %+v", err)
	}
}

func TestRetryAfterHeader(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	for header, want := range map[string]time.Duration{"": 0, "7": 7 * time.Second, "-1": 0, "soon": 0, "Sun, 13 Dec 2026 12:00:09 GMT": 9 * time.Second} {
		if got := retryAfter(header, now); got != want {
			t.Errorf("retryAfter(%q) = %s, want %s", header, got, want)
		}
	}
}

func TestChatHTTPErrorIsTyped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"tools not supported"}`))
	}))
	defer srv.Close()
	_, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusBadRequest {
		t.Fatalf("err = %v", err)
	}
}

func TestChatContentPartsAndObjectArguments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant",
			"content":[{"type":"text","text":"При"},{"type":"text","text":"вет"}],
			"tool_calls":[{"id":"1","type":"function","function":{"name":"x","arguments":{"a":1}}},
			              {"id":"2","type":"function","function":{"name":"y"}}]}}]}`))
	}))
	defer srv.Close()
	msg, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "Привет" || msg.ToolCalls[0].Function.Arguments != `{"a":1}` || msg.ToolCalls[1].Function.Arguments != "{}" {
		t.Fatalf("msg = %+v", msg)
	}
}

func TestChatNullContent(t *testing.T) {
	var m Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":null}`), &m); err != nil || m.Content != "" {
		t.Fatalf("m=%+v err=%v", m, err)
	}
}

func TestChatAnswerInReasoning(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"",
			"reasoning":"The user wants one word.\n\nГотов."},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()

	c := New("k", srv.URL)
	c.ReasoningEffort = "low"
	msg, err := c.Chat(context.Background(), ChatRequest{Model: "m", Messages: []Message{{Role: "user", Content: "?"}}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "Готов." {
		t.Errorf("content = %q", msg.Content)
	}
	if msg.FinishReason != "stop" || msg.Reasoning == "" {
		t.Errorf("finish = %q reasoning = %q", msg.FinishReason, msg.Reasoning)
	}
	if r, _ := gotBody["reasoning"].(map[string]any); r["effort"] != "low" {
		t.Errorf("reasoning в запросе = %v", gotBody["reasoning"])
	}
	// The reasoning is never sent back in the history.
	b, _ := json.Marshal(msg)
	if strings.Contains(string(b), "reasoning") || strings.Contains(string(b), "finish") {
		t.Errorf("лишние поля в истории: %s", b)
	}
}

func TestChatReasoningLeftToCallerWithTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":null,"reasoning_content":"думаю"}}]}`))
	}))
	defer srv.Close()
	msg, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m",
		Tools: []Tool{{Type: "function", Function: ToolFunction{Name: "x"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "" || msg.Reasoning != "думаю" {
		t.Errorf("content = %q reasoning = %q", msg.Content, msg.Reasoning)
	}
}

func TestChatNoReasoningOptionByDefault(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	if _, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := gotBody["reasoning"]; ok {
		t.Errorf("reasoning не должен отправляться без настройки: %v", gotBody["reasoning"])
	}
}

func TestAReplyCutOffInItsThoughtsIsAskedAgainWithShortThinking(t *testing.T) {
	var efforts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatal(err)
		}
		effort := ""
		if in.Reasoning != nil {
			effort = in.Reasoning.Effort
		}
		efforts = append(efforts, effort)
		if len(efforts) == 1 {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning":"Let me check the journal line by line"}}],"usage":{"completion_tokens":4096}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Ошибок нет"}}],"usage":{"completion_tokens":300}}`))
	}))
	defer srv.Close()
	msg, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "Ошибок нет" || strings.Join(efforts, ",") != ",low" || msg.Usage.CompletionTokens != 4396 {
		t.Errorf("answer %q, efforts %v, usage %+v", msg.Content, efforts, msg.Usage)
	}
}

func TestThoughtsThatNeverEndAreNotAnAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning":"Let me check the journal line by line"}}]}`))
	}))
	defer srv.Close()
	msg, err := New("k", srv.URL).Chat(context.Background(), ChatRequest{Model: "m"})
	if err != nil || msg.Content != "" || !msg.CutOff() {
		t.Errorf("%+v, %v", msg, err)
	}
}

func TestAnswerFromReasoning(t *testing.T) {
	cases := map[string]string{
		"Готов.": "Готов.",
		"The user greets. I should reply in Russian.\n\nПривет! Чем помочь?": "Привет! Чем помочь?",
		"Let me think.\nОтвет: Задача добавлена.":                            "Задача добавлена.",
		"<think>hidden</think>Final answer: «Сделано»":                       "Сделано",
		"Planning in English only.":                                          "Planning in English only.",
		"Пользователь спрашивает про сон.\n\nДанных о сне нет.\n\nСкажу, что телефон не присылал.": "Пользователь спрашивает про сон.\n\nДанных о сне нет.\n\nСкажу, что телефон не присылал.",
	}
	for in, want := range cases {
		if got := AnswerFromReasoning(in); got != want {
			t.Errorf("AnswerFromReasoning(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheDirectRouteAnswersWhileTheProxyIsDown(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		asked = append(asked, in.Model)
		if in.Model == "spare" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"message":"spare is not available in your region","type":"model_unavailable_in_region"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	c := New("k", srv.URL)
	c.Interchangeable = []string{"main", "spare"}
	c.ConnectTimeout = 200 * time.Millisecond
	silent := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "socks5", Host: dead.Addr().String()})}}
	c.routes = []route{{name: "proxy", http: silent}, {name: "direct", http: srv.Client()}}
	started := time.Now()
	for range 2 {
		if msg, err := c.Chat(context.Background(), ChatRequest{Model: "spare"}); err != nil || msg.Content != "ок" || msg.Model != "main" {
			t.Fatalf("msg=%+v err=%v", msg, err)
		}
	}
	if time.Since(started) > time.Second {
		t.Errorf("the silent proxy held the answer for %v", time.Since(started))
	}
	if !slices.Equal(asked, []string{"spare", "main", "main"}) {
		t.Errorf("asked %v", asked)
	}
	c.close(c.routeKey(0), 0)
	c.routes[0].http = srv.Client()
	if _, err := c.Chat(context.Background(), ChatRequest{Model: "spare"}); err != nil || asked[3] != "spare" {
		t.Errorf("a model closed on one route stays open on the other: asked %v, err %v", asked, err)
	}
}

func TestACallerThatGaveUpDoesNotCloseTheRoute(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	c := New("k", srv.URL)
	deadline, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, ctx := range map[string]context.Context{"deadline": deadline, "cancel": cancelled} {
		if _, err := c.Chat(ctx, ChatRequest{Model: "m"}); err == nil {
			t.Fatalf("%s: a call that nobody waits for succeeded", name)
		}
		if _, wait := c.open([]string{"m"}); wait > 0 {
			t.Errorf("%s: the caller gave up and the route was closed for %v", name, wait)
		}
	}
}

func TestABrokenConnectionIsTriedAgain(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls < 3 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ок"}}]}`))
	}))
	defer srv.Close()
	c := New("k", srv.URL)
	c.RetryDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	if msg, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err != nil || msg.Content != "ок" {
		t.Fatalf("msg=%+v err=%v calls=%d", msg, err, calls)
	}
}
