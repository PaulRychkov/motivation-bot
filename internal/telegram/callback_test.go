package telegram

import (
	"strings"
	"testing"

	tgmodels "github.com/go-telegram/bot/models"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

func TestCallbackUpdateFromMessage(t *testing.T) {
	u := &tgmodels.Update{ID: 7, CallbackQuery: &tgmodels.CallbackQuery{
		ID:      "cb1",
		Data:    "q:abc:yes",
		From:    tgmodels.User{Username: "pavel"},
		Message: tgmodels.MaybeInaccessibleMessage{Message: &tgmodels.Message{ID: 42, Chat: tgmodels.Chat{ID: 100}}},
	}}
	got, ok := callbackUpdate(u)
	if !ok || got.ChatID != 100 || got.MessageID != 42 || got.CallbackID != "cb1" || got.CallbackData != "q:abc:yes" || got.Text != "" || got.Username != "pavel" {
		t.Fatalf("%+v %v", got, ok)
	}
}

func TestCallbackUpdateFromInaccessibleMessage(t *testing.T) {
	u := &tgmodels.Update{CallbackQuery: &tgmodels.CallbackQuery{
		ID:      "cb2",
		Data:    "q:abc:no",
		Message: tgmodels.MaybeInaccessibleMessage{InaccessibleMessage: &tgmodels.InaccessibleMessage{MessageID: 5, Chat: tgmodels.Chat{ID: 9}}},
	}}
	got, ok := callbackUpdate(u)
	if !ok || got.ChatID != 9 || got.MessageID != 5 {
		t.Fatalf("%+v %v", got, ok)
	}
}

func TestCallbackUpdateWithoutDataOrMessage(t *testing.T) {
	if _, ok := callbackUpdate(&tgmodels.Update{CallbackQuery: &tgmodels.CallbackQuery{ID: "x"}}); ok {
		t.Fatal("empty data must be skipped")
	}
	if _, ok := callbackUpdate(&tgmodels.Update{CallbackQuery: &tgmodels.CallbackQuery{ID: "x", Data: "q:a:yes"}}); ok {
		t.Fatal("callback without message must be skipped")
	}
}

func TestInlineKeyboard(t *testing.T) {
	if inlineKeyboard(contracts.TgOutgoing{}) != nil {
		t.Fatal("no buttons, no keyboard")
	}
	row := []contracts.TgButton{{Text: "Да", Data: "q:1:yes"}, {Text: "Нет", Data: "q:1:no"}, {Text: "long", Data: strings.Repeat("x", 65)}, {Text: "", Data: "q:1:x"}}
	k := inlineKeyboard(contracts.TgOutgoing{Buttons: row})
	if k == nil || len(k.InlineKeyboard) != 1 || len(k.InlineKeyboard[0]) != 2 || k.InlineKeyboard[0][1].CallbackData != "q:1:no" {
		t.Fatalf("%+v", k)
	}
	k = inlineKeyboard(contracts.TgOutgoing{Keyboard: [][]contracts.TgButton{row[:1], {}, row[1:2]}})
	if k == nil || len(k.InlineKeyboard) != 2 || k.InlineKeyboard[1][0].Text != "Нет" {
		t.Fatalf("rows of a form keyboard are kept and empty ones are dropped: %+v", k)
	}
}

func TestAFormKeepsItsKeyboardAfterAPress(t *testing.T) {
	for data, keeps := range map[string]bool{"f:0f3a:toggle:2": true, "q:0f3a:yes": false} {
		if got := keepsKeyboard(data); got != keeps {
			t.Errorf("%s: keeps = %v", data, got)
		}
	}
}
