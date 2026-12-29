package logic

import (
	"testing"
	"time"
)

func TestAnOpenSilenceIsToldApart(t *testing.T) {
	now := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	arrivals := []DataArrival{
		{OccurredAt: now.Add(-30 * time.Hour), CreatedAt: now.Add(-28 * time.Hour)},
		{OccurredAt: now.Add(-29 * time.Hour), CreatedAt: now.Add(-28 * time.Hour)},
		{OccurredAt: now.Add(-10 * time.Hour), CreatedAt: now.Add(-10*time.Hour + time.Minute)},
	}
	closed := MergeSilences(LateData(arrivals, time.Hour), now.Add(-72*time.Hour), now)
	st := &PhoneAppState{Heartbeat: PhoneAppHeartbeat{Enabled: true}, ReceivedAt: now.Add(-3 * time.Hour)}
	out := PhoneLinkReport(closed, st, now.Add(-72*time.Hour), now, time.Hour, time.UTC)
	if out.Count != 1 || out.Total != "2 ч" || out.Open == nil || out.Open.Minutes != 180 || out.TotalWithOpen != "5 ч" {
		t.Fatalf("closed and open: %+v", out)
	}
	if out.Silences[0].From != "10.12 14:00" || out.Silences[0].To != "10.12 16:00" {
		t.Fatalf("episode bounds: %+v", out.Silences[0])
	}
}
