package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAnUndeliveredReminderIsResentWithoutNewCopiesInTheChat(t *testing.T) {
	a := sqliteApp(t, "")
	out := &recordingSender{}
	a.Prod = out
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	iv := models.Intervention{
		ChatProfileID: p.ID, Kind: models.KindMorningPlan, TriggeredBy: models.TriggerSchedule, Body: "Доброе утро! План на сегодня",
		Tone: models.ToneNeutral, SentAt: now.Add(-10 * time.Minute), WindowEndsAt: now.Add(time.Hour), Outcome: models.OutcomePending,
		LocalDate: models.DateOf(now),
	}
	if err := a.DB.Create(&iv).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.sendIntervention(ctx, iv, nil); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		a.pushMu.Lock()
		a.lastPush = map[uuid.UUID]time.Time{}
		a.pushMu.Unlock()
		a.resendStale(ctx)
	}
	var copies []models.DialogMessage
	if err := a.DB.Where("intervention_id = ?", iv.ID).Find(&copies).Error; err != nil {
		t.Fatal(err)
	}
	if len(copies) != 1 {
		t.Fatalf("every resend added the reminder to the chat again: %d copies", len(copies))
	}
	sent := out.outgoing(t)
	if len(sent) != 4 {
		t.Fatalf("Telegram gets the first send and the three resends: %d", len(sent))
	}
	for _, m := range sent {
		if m.DialogID != copies[0].ID.String() || m.Text != iv.Body {
			t.Fatalf("a resend is not the same message: %+v", m)
		}
	}
}
