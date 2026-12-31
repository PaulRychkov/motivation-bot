package logic

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func toldByPhone(sent, sleep, workout, written string) PhoneAppHeartbeat {
	at, _ := time.Parse(time.RFC3339, sent)
	return PhoneAppHeartbeat{SentAt: at, Diagnostics: json.RawMessage(fmt.Sprintf(`{"band":{"written_at":%q}}`, written)), Checks: []PhoneAppCheck{
		{ID: "health_sleep_data", State: PhoneCheckOK, Detail: "последний: " + sleep},
		{ID: "health_workout_data", State: PhoneCheckOK, Detail: "последняя: " + workout},
	}}
}

func TestTheLastNightIsReadFromThePhoneSignal(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	for _, c := range []struct{ sent, sleep, from, to string }{
		{"2026-12-30T21:34:36Z", "30.12 01:40–14:26", "2026-12-30T01:40", "2026-12-30T14:26"},
		{"2026-12-30T21:34:36Z", "29.12 23:10–07:05", "2026-12-29T23:10", "2026-12-30T07:05"},
		{"2027-01-01T04:00:00Z", "31.12 23:50–08:15", "2026-12-31T23:50", "2027-01-01T08:15"},
	} {
		night, said := toldByPhone(c.sent, c.sleep, "", "").LastNight(loc)
		if !said || night.From.In(loc).Format("2006-01-02T15:04") != c.from || night.To.In(loc).Format("2006-01-02T15:04") != c.to {
			t.Errorf("%s: %v %v", c.sleep, said, night)
		}
	}
	silent := toldByPhone("2026-12-30T21:34:36Z", "", "", "")
	silent.Checks[0].State, silent.Checks[0].Detail = PhoneCheckWarn, "за 7 дней ни одной записи"
	if _, said := silent.LastNight(loc); said {
		t.Error("a phone without nights told one")
	}
}

func TestTheBandIsKnownUpToItsLastHandoverOnlyWhenNothingIsOnTheWay(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	hb := toldByPhone("2026-12-30T21:34:36Z", "30.12 01:40–14:26", "29.12 12:58–16:10", "2026-12-30T16:24:33.242Z")
	gym := HealthSession{Kind: PhoneWorkout, Start: time.Date(2026, 12, 29, 7, 58, 43, 0, time.UTC), End: time.Date(2026, 12, 29, 11, 10, 44, 0, time.UTC)}
	night := HealthSession{Kind: PhoneSleep, Start: time.Date(2026, 12, 29, 20, 40, 0, 0, time.UTC), End: time.Date(2026, 12, 30, 9, 26, 0, 0, time.UTC)}
	if known := hb.BandHandedOver([]HealthSession{gym, night}, loc); known.Format(time.TimeOnly) != "16:24:33" {
		t.Errorf("everything has come, known until %s", known)
	}
	night.End = time.Date(2026, 12, 30, 2, 40, 0, 0, time.UTC)
	if known := hb.BandHandedOver([]HealthSession{gym, night}, loc); !known.IsZero() {
		t.Errorf("half of the night is still on the phone, known until %s", known)
	}
}

func TestAProlongedNightGivesWayToTheFullRecord(t *testing.T) {
	night := func(end string, modified int64) models.DeviceEvent {
		return models.DeviceEvent{Kind: PhoneSleep, OccurredAt: time.Date(2026, 12, 29, 20, 40, 0, 0, time.UTC), CreatedAt: time.Date(2026, 12, 30, 2, 49, 0, 0, time.UTC),
			Detail: []byte(fmt.Sprintf(`{"end":%q,"record_id":"a","modified_ms":%d,"stages":[{"start":"2026-12-29T20:40:00.000Z","end":"2026-12-29T21:00:00.000Z","stage":"deep"}]}`, end, modified))}
	}
	now, to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 30, 9, 26, 0, 0, time.UTC)
	said := SaidSpan{From: time.Date(2026, 12, 29, 20, 40, 0, 0, time.UTC), To: to}
	cut := night("2026-12-30T02:40:00.000Z", 5)
	longer, grown := Prolonged(cut, said, to.Add(7*time.Hour), now)
	if !grown || !longer.CreatedAt.Equal(now) || !FirstSeen(longer).Equal(cut.CreatedAt) {
		t.Fatalf("%v %+v", grown, longer)
	}
	whole := HealthSessions([]models.DeviceEvent{longer})[0]
	if !whole.End.Equal(to) || whole.MaybeUnfinished() || sleepLine(whole, time.UTC).DeepMinutes != 0 {
		t.Errorf("%+v", whole)
	}
	if _, again := Prolonged(longer, said, to, now); again {
		t.Error("the same night grew twice")
	}
	if full := night("2026-12-30T09:26:00.000Z", 6); !Supersedes(full, longer) || Supersedes(cut, longer) {
		t.Error("the full record must replace the told one, the cut one must not")
	}
}
