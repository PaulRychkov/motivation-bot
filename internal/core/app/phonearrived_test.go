package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestThePhoneComingBackNamesTheSleepAndWorkoutItBrought(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	now := time.Now().UTC()
	stamp := func(at time.Time) string { return at.Format(time.RFC3339Nano) }
	session := func(kind, id string, from, to time.Time, extra string) string {
		return fmt.Sprintf(`{"t":%q,"kind":%q,"record_id":%q,"end":%q,"label":"Mi Fitness"%s}`, stamp(from), kind, id, stamp(to), extra)
	}
	unlock := fmt.Sprintf(`{"t":%q,"kind":"unlocked"}`, stamp(now.Add(-time.Minute)))
	beat := func(id string) {
		t.Helper()
		if _, err := a.IngestPhoneUsage(ctx, heartbeatEvent(id, `{"id":"usage","title":"Доступ к истории использования","state":"ok","required":true}`)); err != nil {
			t.Fatal(err)
		}
	}
	check := func() string {
		t.Helper()
		p, err := a.ProfileByChatID(ctx, testChatID)
		if err != nil {
			t.Fatal(err)
		}
		p.QuietStartMin, p.QuietEndMin, p.PausedUntil = nil, nil, nil
		a.checkPhoneApps(ctx, []models.ChatProfile{p})
		texts := sentTexts(sender)
		if len(texts) == 0 {
			t.Fatal("nothing was sent")
		}
		return texts[len(texts)-1]
	}
	goSilent := func() {
		t.Helper()
		if err := a.DB.Model(&models.DeviceEvent{}).Where("chat_id = ?", testChatID).Update("created_at", now.Add(-20*time.Hour)).Error; err != nil {
			t.Fatal(err)
		}
		st := a.PhoneAppStatus(ctx, testChatID)
		st.ReceivedAt = time.Now().UTC().Add(-3 * time.Hour)
		value, _ := json.Marshal(st)
		if err := a.UpsertNote(ctx, phoneAppKey(testChatID), value, nil); err != nil {
			t.Fatal(err)
		}
		if text := check(); !strings.Contains(text, "не выходило на связь") {
			t.Fatalf("silence is told first: %s", text)
		}
	}

	known := session("sleep", "known", now.Add(-40*time.Hour), now.Add(-34*time.Hour), "")
	healthBatch(t, a, "before", known)
	beat("h1")
	goSilent()

	healthBatch(t, a, "back", strings.Join([]string{
		known,
		session("sleep", "night", now.Add(-12*time.Hour), now.Add(-5*time.Hour), ""),
		session("workout", "gym", now.Add(-4*time.Hour), now.Add(-4*time.Hour+46*time.Minute), `,"exercise":"strength_training","kcal":320,"avg_bpm":128`),
		unlock,
	}, ","))
	beat("h2")
	text := check()
	for _, want := range []string{"снова на связи", "Пришло: сон ", ", 7 ч; тренировка (силовая) ", ", 46 мин, 320 ккал, пульс 128."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in: %s", want, text)
		}
	}
	if strings.Contains(text, "6 ч") {
		t.Errorf("a night he was already known to have is told again: %s", text)
	}

	goSilent()
	healthBatch(t, a, "screen", unlock)
	beat("h3")
	if text := check(); !strings.Contains(text, "снова на связи") || strings.Contains(text, "Пришло") {
		t.Errorf("screen time alone stays one phrase: %s", text)
	}
}
