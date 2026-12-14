package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"go.uber.org/zap"
)

func TestDeliver(t *testing.T) {
	offline := fmt.Errorf("error do request for method sendMessage, %w", &url.Error{Op: "Post", URL: "x", Err: errors.New("proxy is down")})
	busy := &tgbot.TooManyRequestsError{Message: "too many requests"}
	badGateway := errors.New("error decode response body for method sendMessage, <html>, invalid character")
	badReply := fmt.Errorf("%w, message to be replied not found", tgbot.ErrorBadRequest)
	blocked := fmt.Errorf("%w, bot was blocked by the user", tgbot.ErrorForbidden)
	decoded := errors.New("error decode response result for method sendMessage, unexpected end")
	cases := []struct {
		name   string
		errs   []error
		reply  bool
		calls  int
		failed bool
	}{
		{name: "goes out at once", calls: 1},
		{name: "survives a network failure", errs: []error{offline, busy, badGateway}, calls: 4},
		{name: "drops a reply to a deleted message", errs: []error{badReply}, reply: true, calls: 2},
		{name: "gives up on a blocked chat", errs: []error{blocked, blocked}, calls: 1, failed: true},
		{name: "never repeats what may have been delivered", errs: []error{decoded, decoded}, calls: 1, failed: true},
	}
	for _, tc := range cases {
		calls := 0
		send := func(_ context.Context, p *tgbot.SendMessageParams) (*tgmodels.Message, error) {
			calls++
			if calls <= len(tc.errs) {
				return nil, tc.errs[calls-1]
			}
			if tc.reply && p.ReplyParameters != nil {
				t.Errorf("%s: the reply is dropped after the refusal", tc.name)
			}
			return &tgmodels.Message{ID: 7}, nil
		}
		params := &tgbot.SendMessageParams{ChatID: int64(1), Text: "x"}
		if tc.reply {
			params.ReplyParameters = &tgmodels.ReplyParameters{MessageID: 5}
		}
		sent, err := deliver(context.Background(), send, params, retrier{[]time.Duration{time.Millisecond}, time.Minute, zap.NewNop()})
		if calls != tc.calls || (err != nil) != tc.failed || (err == nil && sent.ID != 7) {
			t.Errorf("%s: calls %d, err %v", tc.name, calls, err)
		}
	}
}

func TestDeliverStopsAtTheLimitAndOnShutdown(t *testing.T) {
	fail := func(context.Context, *tgbot.SendMessageParams) (*tgmodels.Message, error) {
		return nil, &url.Error{Op: "Post", URL: "x", Err: errors.New("down")}
	}
	if _, err := deliver(context.Background(), fail, &tgbot.SendMessageParams{}, retrier{[]time.Duration{5 * time.Millisecond}, 30 * time.Millisecond, zap.NewNop()}); err == nil {
		t.Fatal("an endless outage ends with an error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := deliver(ctx, fail, &tgbot.SendMessageParams{}, retrier{[]time.Duration{time.Minute}, time.Hour, zap.NewNop()}); !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 5*time.Second {
		t.Fatalf("shutdown interrupts the wait: %v", err)
	}
}
