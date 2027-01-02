package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestTheBotOwnsUpToItsOwnOutageOnSQLite(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	p.QuietStartMin, p.QuietEndMin, p.PausedUntil = nil, nil, nil
	back := time.Now().UTC().Add(-time.Hour)
	fell := back.Add(-55 * time.Hour)

	a.markAlive(ctx, fell)
	a.markAlive(ctx, fell.Add(2*time.Minute))
	if got := a.outages(ctx); len(got) != 0 {
		t.Fatalf("two minutes are not an outage: %+v", got)
	}
	a.markAlive(ctx, back)
	a.markAlive(ctx, back.Add(time.Minute))
	got := a.outages(ctx)
	if len(got) != 1 || !got[0].From.Equal(fell.Add(2*time.Minute)) || !got[0].To.Equal(back) {
		t.Fatalf("outages %+v", got)
	}

	kept := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneUnlocked, OccurredAt: back.Add(-3 * time.Hour), Detail: []byte("{}")}
	if err := a.DB.Create(&kept).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	a.tellOutage(ctx, []models.ChatProfile{p}, now)
	a.tellOutage(ctx, []models.ChatProfile{p}, now)
	texts := sentTexts(sender)
	if hold := a.writeHold(ctx, p, time.UTC, now, ""); hold != "" {
		t.Skipf("the night rule holds it back at this hour: %s", hold)
	}
	if len(texts) != 1 || !strings.Contains(texts[0], "Бот не работал с ") || !strings.Contains(texts[0], "(54 ч 58 мин)") || !strings.Contains(texts[0], "Телефон ни при чём") {
		t.Fatalf("one honest message: %q", texts)
	}
}

func TestAShortOutageIsKeptButNotReported(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	a.markAlive(ctx, now.Add(-100*time.Minute))
	a.markAlive(ctx, now.Add(-60*time.Minute))
	a.tellOutage(ctx, []models.ChatProfile{p}, now)
	if len(a.outages(ctx)) != 1 || !a.servedSince(ctx).Equal(now.Add(-60*time.Minute)) || len(sentTexts(sender)) != 0 {
		t.Fatalf("outages %+v, sent %q", a.outages(ctx), sentTexts(sender))
	}
}
