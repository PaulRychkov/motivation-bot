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
	var notes int64
	if err := a.DB.Model(&models.AgentRun{}).Where("kind = ?", kindResend).Count(&notes).Error; err != nil {
		t.Fatal(err)
	}
	if notes != 0 {
		t.Errorf("a message the app shows is called undelivered %d times", notes)
	}
}

func TestResendsGetRarerWhileTelegramIsClosed(t *testing.T) {
	sent := time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)
	last, pushes := sent, 0
	for now := sent; now.Before(sent.Add(14 * time.Hour)); now = now.Add(time.Minute) {
		if resendDue(sent, last, now) {
			last = now
			pushes++
		}
		if now.Equal(sent.Add(10*time.Minute)) && pushes != 2 {
			t.Errorf("%d resends in the first ten minutes", pushes)
		}
	}
	if pushes < 6 || pushes > 10 {
		t.Errorf("%d resends in a day", pushes)
	}
}
