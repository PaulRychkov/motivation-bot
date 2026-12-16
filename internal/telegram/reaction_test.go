package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tgbot "github.com/go-telegram/bot"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

type apiCall struct {
	method string
	form   map[string]string
}

type fakeTelegram struct {
	mu    sync.Mutex
	calls []apiCall
	reply string
	sent  []string
}

func (f *fakeTelegram) Send(topic, _ string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, topic)
	return nil
}

func (f *fakeTelegram) made() []apiCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]apiCall(nil), f.calls...)
}

func (f *fakeTelegram) confirmations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func (f *fakeTelegram) serve(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		call := apiCall{method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], form: map[string]string{}}
		for name, values := range r.MultipartForm.Value {
			call.form[name] = values[0]
		}
		f.mu.Lock()
		f.calls = append(f.calls, call)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, f.reply)
	}
}

func reactionStand(t *testing.T, reply string) (*fakeTelegram, *Service) {
	t.Helper()
	fake := &fakeTelegram{reply: reply}
	api := httptest.NewServer(fake.serve(t))
	t.Cleanup(api.Close)
	bot, err := tgbot.New("1:test", tgbot.WithServerURL(api.URL), tgbot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	return fake, &Service{Bot: bot, Prod: fake, Log: zap.NewNop()}
}

func outgoing(t *testing.T, s *Service, msg contracts.TgOutgoing) {
	t.Helper()
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.HandleOutgoing(context.Background(), kafkax.TopicTgOutgoing, nil, raw); err != nil {
		t.Fatalf("a reaction failed the consumer: %v", err)
	}
}

func TestAReactionIsSetOnTheMessage(t *testing.T) {
	fake, s := reactionStand(t, `{"ok":true,"result":true}`)
	outgoing(t, s, contracts.TgOutgoing{CorrelationID: "r1", ChatID: 100, ReactTo: 55, Reaction: "👍"})
	calls := fake.made()
	if len(calls) != 1 || calls[0].method != "setMessageReaction" {
		t.Fatalf("telegram got %+v", calls)
	}
	form := calls[0].form
	var reactions []map[string]string
	if err := json.Unmarshal([]byte(form["reaction"]), &reactions); err != nil {
		t.Fatalf("the reaction field %q: %v", form["reaction"], err)
	}
	if form["chat_id"] != "100" || form["message_id"] != "55" || len(reactions) != 1 || reactions[0]["type"] != "emoji" || reactions[0]["emoji"] != "👍" {
		t.Errorf("the request is %+v", form)
	}
	if sent := fake.confirmations(); len(sent) != 0 {
		t.Errorf("a reaction was confirmed as a sent message: %v", sent)
	}
}

func TestAnEmptyReactionClearsIt(t *testing.T) {
	fake, s := reactionStand(t, `{"ok":true,"result":true}`)
	outgoing(t, s, contracts.TgOutgoing{CorrelationID: "r2", ChatID: 100, ReactTo: 55})
	calls := fake.made()
	if len(calls) != 1 || calls[0].method != "setMessageReaction" {
		t.Fatalf("telegram got %+v", calls)
	}
	if _, set := calls[0].form["reaction"]; set || calls[0].form["message_id"] != "55" {
		t.Errorf("the request still carries a reaction: %+v", calls[0].form)
	}
}

func TestARefusedReactionIsNotAnError(t *testing.T) {
	fake, s := reactionStand(t, `{"ok":false,"error_code":400,"description":"Bad Request: REACTION_INVALID"}`)
	outgoing(t, s, contracts.TgOutgoing{CorrelationID: "r3", ChatID: 100, ReactTo: 55, Reaction: "🤷"})
	if calls, sent := fake.made(), fake.confirmations(); len(calls) != 1 || len(sent) != 0 {
		t.Errorf("calls %+v, confirmations %v", calls, sent)
	}
}
