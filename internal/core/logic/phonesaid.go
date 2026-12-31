package logic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	sleepCheck   = "health_sleep_data"
	workoutCheck = "health_workout_data"
	spokenSlack  = time.Minute
)

var spokenSpan = regexp.MustCompile(`(\d{2})\.(\d{2}) (\d{2}:\d{2})–(\d{2}:\d{2})`)

type SaidSpan struct {
	From, To time.Time
}

func (h PhoneAppHeartbeat) LastNight(loc *time.Location) (SaidSpan, bool) {
	return h.lastSpan(sleepCheck, loc)
}

func (h PhoneAppHeartbeat) lastSpan(check string, loc *time.Location) (SaidSpan, bool) {
	at := slices.IndexFunc(h.Checks, func(c PhoneAppCheck) bool { return c.ID == check && c.State == PhoneCheckOK })
	if at < 0 || h.SentAt.IsZero() {
		return SaidSpan{}, false
	}
	said := spokenSpan.FindStringSubmatch(h.Checks[at].Detail)
	if said == nil {
		return SaidSpan{}, false
	}
	moment := func(clock string) (time.Time, error) {
		return time.ParseInLocation("2006.01.02 15:04", fmt.Sprintf("%d.%s.%s %s", h.SentAt.In(loc).Year(), said[2], said[1], clock), loc)
	}
	from, err := moment(said[3])
	to, late := moment(said[4])
	if err != nil || late != nil {
		return SaidSpan{}, false
	}
	if !to.After(from) {
		to = to.AddDate(0, 0, 1)
	}
	if from.After(h.SentAt) {
		from, to = from.AddDate(-1, 0, 0), to.AddDate(-1, 0, 0)
	}
	return SaidSpan{From: from.UTC(), To: to.UTC()}, true
}

func (h PhoneAppHeartbeat) BandWrittenAt() time.Time {
	var d struct {
		Band struct {
			WrittenAt string `json:"written_at"`
		} `json:"band"`
	}
	if json.Unmarshal(h.Diagnostics, &d) != nil {
		return time.Time{}
	}
	at, err := time.Parse(time.RFC3339Nano, d.Band.WrittenAt)
	if err != nil {
		return time.Time{}
	}
	return at.UTC()
}

func (h PhoneAppHeartbeat) BandHandedOver(received []HealthSession, loc *time.Location) time.Time {
	for kind, check := range map[string]string{PhoneSleep: sleepCheck, PhoneWorkout: workoutCheck} {
		last, said := h.lastSpan(check, loc)
		arrived := slices.ContainsFunc(received, func(s HealthSession) bool {
			return s.Kind == kind && !s.End.Before(last.To.Add(-spokenSlack))
		})
		if said && !arrived {
			return time.Time{}
		}
	}
	return h.BandWrittenAt()
}

func Prolonged(ev models.DeviceEvent, night SaidSpan, written, now time.Time) (models.DeviceEvent, bool) {
	fields := map[string]any{}
	var d healthDetail
	if ev.Kind != PhoneSleep || json.Unmarshal(ev.Detail, &fields) != nil || json.Unmarshal(ev.Detail, &d) != nil {
		return ev, false
	}
	end, err := time.Parse(time.RFC3339Nano, d.End)
	if err != nil || !night.From.Before(end) || !ev.OccurredAt.Before(night.To) || night.To.Sub(end) < spokenSlack {
		return ev, false
	}
	if written.Before(night.To) {
		written = night.To
	}
	fields["first_seen"] = FirstSeen(ev).Format(time.RFC3339Nano)
	fields["end"] = night.To.Format(time.RFC3339Nano)
	fields["modified_ms"] = written.UnixMilli()
	fields["told"] = true
	detail, err := json.Marshal(fields)
	if err != nil {
		return ev, false
	}
	ev.Detail, ev.CreatedAt = detail, now.UTC()
	return ev, true
}
