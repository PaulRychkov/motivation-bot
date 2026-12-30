package tools

import (
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestOnlyATimeHeNamedIsTaken(t *testing.T) {
	at := func(hour, minute int) *time.Time {
		moment := time.Date(2026, 3, 2, hour, minute, 0, 0, time.UTC)
		return &moment
	}
	for _, tc := range []struct {
		said  string
		start *time.Time
		kept  bool
	}{
		{"я там уже был", at(7, 10), false},
		{"закончил в 8:20", at(7, 10), false},
		{"пошёл в 7:10", at(7, 10), true},
		{"занимался минут сорок", at(19, 0), false},
		{"пришёл в семь вечера", at(19, 0), true},
		{"вышел в полвосьмого", at(7, 30), true},
		{"вышел без пятнадцати восемь", at(7, 45), true},
		{"пришёл минут двадцать назад", at(7, 10), true},
		{"пришёл в полдень", at(12, 0), true},
	} {
		in := models.EventStartRequest{StartedAt: tc.start}
		dropped := keepOnlyNamed(&in, tc.said)
		if kept := in.StartedAt != nil; kept != tc.kept || kept == (len(dropped) > 0) {
			t.Errorf("%q with %s: kept %v, dropped %v", tc.said, tc.start.Format("15:04"), kept, dropped)
		}
	}
}

func TestATimeFromThePlanIsShownAsSuch(t *testing.T) {
	start := time.Date(2026, 3, 2, 7, 10, 0, 0, time.UTC)
	end := start.Add(70 * time.Minute)
	view := EventReportView("Зал", models.EventRun{StartedAt: start, EndedAt: &end, StartByPlan: true}, time.UTC)
	if view["started"] != "07:10"+unnamedByLength || view["ended"] != "08:20" {
		t.Fatalf("view %+v", view)
	}
	view = EventReportView("Зал", models.EventRun{StartedAt: start, EndedAt: &end, StartByPlan: true, EndByPlan: true}, time.UTC)
	if view["started"] != "07:10"+unnamedByPlan || view["ended"] != "08:20"+unnamedByPlan {
		t.Fatalf("view %+v", view)
	}
}
