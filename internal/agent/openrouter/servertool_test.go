package openrouter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServerToolEntryHasNoFunctionKey(t *testing.T) {
	raw, err := json.Marshal(ServerTool("vercel:parallel_search", map[string]any{"mode": "fast"}))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"type":"vercel:parallel_search","config":{"mode":"fast"}}` {
		t.Fatalf("%s", raw)
	}
	bare, err := json.Marshal(ServerTool("vercel:perplexity_search", nil))
	if err != nil || string(bare) != `{"type":"vercel:perplexity_search"}` {
		t.Fatalf("%s %v", bare, err)
	}
}

func TestFunctionToolsMarshalAsBefore(t *testing.T) {
	for name, tc := range map[string]struct {
		tool Tool
		want string
	}{
		"name only":    {Tool{Type: "function", Function: ToolFunction{Name: "x"}}, `{"type":"function","function":{"name":"x"}}`},
		"all fields":   {Tool{Type: "function", Function: ToolFunction{Name: "get", Description: "d", Parameters: map[string]any{"type": "object"}}}, `{"type":"function","function":{"name":"get","description":"d","parameters":{"type":"object"}}}`},
		"empty name":   {Tool{Type: "function"}, `{"type":"function","function":{"name":""}}`},
		"untyped name": {Tool{Function: ToolFunction{Name: "x"}}, `{"type":"","function":{"name":"x"}}`},
	} {
		raw, err := json.Marshal(tc.tool)
		if err != nil || string(raw) != tc.want {
			t.Errorf("%s: %s %v", name, raw, err)
		}
	}
}

func TestServerToolsAreRecognisedByTheirShape(t *testing.T) {
	if !ServerTool("vercel:parallel_search", nil).IsServerTool() {
		t.Error("the gateway entry is a server tool")
	}
	if (Tool{Type: "function", Function: ToolFunction{Name: "x"}}).IsServerTool() || (Tool{Type: "function"}).IsServerTool() {
		t.Error("a function tool is not a server tool")
	}
}

func TestChatSendsAServerToolAndKeepsTheAnswerInContent(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"{\"products\":[]}","reasoning":"думал"}}]}`))
	}))
	defer srv.Close()

	msg, err := New("key", srv.URL).Chat(context.Background(), ChatRequest{
		Model:     "some/model",
		Messages:  []Message{{Role: "user", Content: "найди"}},
		Tools:     []Tool{ServerTool("vercel:parallel_search", map[string]any{"mode": "fast"})},
		MaxTokens: 5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != `{"products":[]}` {
		t.Fatalf("content %q", msg.Content)
	}
	tools, _ := sent["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools: %v", sent["tools"])
	}
	entry, _ := tools[0].(map[string]any)
	if _, has := entry["function"]; has || entry["type"] != "vercel:parallel_search" {
		t.Fatalf("entry: %v", entry)
	}
	if config, _ := entry["config"].(map[string]any); config["mode"] != "fast" {
		t.Fatalf("config: %v", entry["config"])
	}
	if sent["max_tokens"] != float64(5000) {
		t.Fatalf("max_tokens: %v", sent["max_tokens"])
	}
}
