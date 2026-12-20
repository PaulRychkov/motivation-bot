package app

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestPavelWritingPastMidnightIsStillTheSameDay(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc := a.location(p)
	midnight := time.Now().In(loc).Truncate(time.Hour)
	midnight = time.Date(midnight.Year(), midnight.Month(), midnight.Day(), 0, 0, 0, 0, loc)
	say := func(at time.Time) {
		t.Helper()
		text := "еда"
		if err := a.DB.Create(&models.DialogMessage{ChatProfileID: p.ID, Role: models.RoleUser, Content: &text, Origin: models.OriginDialog, CreatedAt: at.UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	say(midnight.Add(-40 * time.Minute))
	at := midnight.Add(22 * time.Minute)
	say(at)
	got := a.dayAt(ctx, testChatID, loc, at.UTC(), at.Add(time.Minute).UTC())
	if want := midnight.AddDate(0, 0, -1).Format("2006-01-02"); got.Date != want {
		t.Fatalf("a message at 00:22 after writing at 23:20 belongs to %s, want %s", got.Date, want)
	}
	asleep := a.dayAt(ctx, testChatID, loc, midnight.Add(9*time.Hour).UTC(), midnight.Add(9*time.Hour).UTC())
	if asleep.Date != midnight.Format("2006-01-02") {
		t.Fatalf("the morning after a night without signs is the new day, got %s", asleep.Date)
	}
}
