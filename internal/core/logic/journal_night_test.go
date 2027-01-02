package logic

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestWhatHappenedAfterMidnightBelongsToTheDayBeforeSleep(t *testing.T) {
	loc := time.FixedZone("", 5*3600)
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 29, hour, minute, 0, 0, loc) }
	entries := []models.JournalEntry{
		{At: at(0, 52), Kind: JournalPomodoro, Title: "ночной помидор"},
		{At: at(3, 0), Kind: JournalSleep, Title: "сон"},
		{At: at(12, 10), Kind: JournalPomodoro, Title: "дневной помидор"},
	}
	text := JournalText(entries, map[string]time.Time{"2026-12-29": at(11, 30)}, loc)
	for _, want := range []string{"- (ещё день 28.12, до сна) 00:52 ночной помидор", "- 03:00 сон", "- 12:10 дневной помидор"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(JournalText(entries, nil, loc), "ещё день") {
		t.Error("without a known start of the day nothing is marked")
	}
}
