package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func TestABlockedTelegramIsLeftAloneUntilHeWritesThere(t *testing.T) {
	a := sqliteApp(t, "")
	out := &recordingSender{}
	a.Prod = out
	ctx := context.Background()
	handle := func(topic string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.HandleKafka(ctx, topic, nil, b); err != nil {
			t.Fatal(err)
		}
	}
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	say := func(text string) {
		t.Helper()
		if _, err := a.post(ctx, p, post{Text: text}); err != nil {
			t.Fatal(err)
		}
	}

	say("первое")
	handle(kafkax.TopicTgSent, contracts.TgSent{CorrelationID: "msg:1", ChatID: testChatID, Blocked: true})
	say("второе")
	if texts := sentTexts(out); len(texts) != 1 {
		t.Fatalf("after 403 nothing goes to Telegram: %q", texts)
	}
	var kept int64
	a.DB.Model(&models.DialogMessage{}).Where("content = ? AND deleted_at IS NULL", "второе").Count(&kept)
	if kept != 1 {
		t.Fatalf("the message stays in the app: %d", kept)
	}

	handle(kafkax.TopicTgUpdates, contracts.TgUpdate{ChatID: testChatID, Text: "из приложения", Channel: contracts.ChannelApp, Date: time.Now()})
	say("третье")
	if texts := sentTexts(out); len(texts) != 1 {
		t.Fatalf("writing in the app does not reopen Telegram: %q", texts)
	}
	handle(kafkax.TopicTgUpdates, contracts.TgUpdate{ChatID: testChatID, Text: "привет", Channel: contracts.ChannelTelegram, Date: time.Now()})
	say("четвёртое")
	if texts := sentTexts(out); len(texts) != 2 || texts[1] != "четвёртое" {
		t.Fatalf("he wrote in Telegram: %q", texts)
	}
}
