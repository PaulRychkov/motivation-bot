package app

import (
	"context"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestTheAppDialogIsAlsoInTelegram(t *testing.T) {
	a := sqliteApp(t, "")
	out := &recordingSender{}
	a.Prod = out
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	said := "съел плов"
	if _, err := a.AppendDialogMessage(ctx, testChatID, models.DialogAppend{Role: models.RoleUser, Content: &said, Origin: models.OriginDialog, FromApp: true}); err != nil {
		t.Fatal(err)
	}
	typed := "и чай"
	if _, err := a.AppendDialogMessage(ctx, testChatID, models.DialogAppend{Role: models.RoleUser, Content: &typed, Origin: models.OriginDialog}); err != nil {
		t.Fatal(err)
	}
	reply, err := a.SendMessage(ctx, testChatID, contracts.ChannelApp, models.OutgoingMessage{Text: "Записал плов и чай", Origin: models.OriginBackground})
	if err != nil {
		t.Fatal(err)
	}
	msgs := out.outgoing(t)
	if len(msgs) != 2 {
		t.Fatalf("Telegram gets the app message and the reply, nothing more: %+v", msgs)
	}
	if msgs[0].Text != "Из приложения: съел плов" || msgs[0].DialogID != "" {
		t.Errorf("the app message in Telegram: %+v", msgs[0])
	}
	if !strings.Contains(msgs[1].Text, "Записал плов и чай") || msgs[1].DialogID != reply.ID.String() {
		t.Errorf("the reply to the app goes to Telegram too: %+v", msgs[1])
	}
}
