package run

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAReplyIsKeptWithTheMessageFromEitherChannel(t *testing.T) {
	var kept []models.DialogAppend
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in models.DialogAppend
		_ = json.NewDecoder(r.Body).Decode(&in)
		kept = append(kept, in)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(core.Close)
	svc := &Service{Core: coreclient.New(core.URL), Log: zap.NewNop()}
	target, telegramID := uuid.New(), int64(55)
	for _, upd := range []contracts.TgUpdate{
		{ChatID: testChat, Text: "да", Channel: contracts.ChannelApp, ReplyTo: target.String()},
		{ChatID: testChat, Text: "да", MessageID: 7, ReplyToMessageID: &telegramID},
	} {
		if err := svc.rememberUpdate(context.Background(), upd); err != nil {
			t.Fatal(err)
		}
	}
	if len(kept) != 2 || kept[0].ReplyTo == nil || *kept[0].ReplyTo != target || !kept[0].FromApp ||
		kept[1].ReplyTo != nil || kept[1].ReplyToTelegramMessageID == nil || *kept[1].ReplyToTelegramMessageID != telegramID || kept[1].FromApp {
		t.Errorf("%+v", kept)
	}
}
