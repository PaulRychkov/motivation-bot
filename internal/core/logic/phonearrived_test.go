package logic

import (
	"testing"
	"time"
)

func TestTheReturnNamesTheSleepAndTheWorkoutsThatCame(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Qyzylorda")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, loc) }
	since, told, now := at(29, 1, 35), at(29, 3, 0), at(29, 11, 20)
	came := []HealthSession{
		{Kind: PhoneSleep, Start: at(28, 23, 10), End: at(29, 6, 40)},
		{Kind: PhoneWorkout, Start: at(28, 18, 0), End: at(28, 18, 20), Exercise: "other"},
		{Kind: PhoneWorkout, Start: at(29, 9, 0), End: at(29, 9, 46), Exercise: "strength_training", Measured: Measured{Kcal: 320, HeartAvg: 128, HeartMax: 165}},
	}
	for _, tt := range []struct {
		name    string
		arrived []HealthSession
		want    string
	}{
		{
			name: "sleep and workouts", arrived: came,
			want: "Приложение на телефоне снова на связи, молчало с 01:35. Пришло: сон 28.12 23:10–06:40, 7 ч 30 мин; " +
				"тренировка 28.12 18:00–18:20, 20 мин; тренировка (силовая) 09:00–09:46, 46 мин, пульс 128, макс. 165, 320 ккал.",
		},
		{name: "only screen time", want: "Приложение на телефоне снова на связи, молчало с 01:35."},
	} {
		st := &PhoneAppState{Heartbeat: PhoneAppHeartbeat{Enabled: true}, ReceivedAt: now.Add(-time.Minute), Arrived: tt.arrived}
		notices := PhoneAppNotices(st, PhoneAppAlerts{SilentSince: &since, SilentSent: &told}, now, time.Hour, loc)
		if len(notices) != 1 || notices[0].Text != tt.want {
			t.Errorf("%s: %+v", tt.name, notices)
		}
	}
}
