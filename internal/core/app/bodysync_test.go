package app

import (
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
)

func TestAWorkoutThatArrivedLateStillGoesToTheHistory(t *testing.T) {
	now := time.Date(2026, 12, 28, 21, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	got := freshWorkouts([]logic.HealthSession{
		{RecordID: "late", Start: ago(9), Seen: ago(0)},
		{RecordID: "old", Start: ago(9), Seen: ago(8)},
		{RecordID: "new", Start: ago(1), Seen: ago(1)},
	}, ago(3))
	if len(got) != 2 || got[0].RecordID != "late" || got[1].RecordID != "new" {
		t.Errorf("%+v", got)
	}
}
