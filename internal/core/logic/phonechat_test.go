package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func withChat(st *PhoneAppState, at time.Time, health, usage string) *PhoneAppState {
	st.Chat = &PhoneChatState{Sync: PhoneChatSync{ChatID: 1, Health: health, Usage: usage}, ReceivedAt: at}
	return st
}

func TestPhoneChatCountsAsContactOnlyForWhatItReads(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	old := now.Add(-10 * time.Hour)
	recent := now.Add(-10 * time.Minute)

	if st := withChat(heartbeatState(old, true), recent, "ok", "ok"); PhoneSilent(st, now, time.Hour) || !st.Contact().Equal(recent) {
		t.Errorf("чат с доступом к экрану должен считаться связью: %v", st.Contact())
	}
	for _, access := range [][2]string{{"ok", "ask"}, {"ask", "ask"}, {"ok", "failed"}} {
		if st := withChat(heartbeatState(old, true), recent, access[0], access[1]); !PhoneSilent(st, now, time.Hour) || !st.Contact().Equal(old) {
			t.Errorf("без экрана из чата телефон не виден %v: %v", access, st.Contact())
		}
	}
}

func TestSilentFocusIsStillReportedAndSaysWhatTheChatSends(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	focus := now.Add(-3 * time.Hour)

	for access, want := range map[[2]string]string{
		{"ok", "ok"}:   "сон, тренировки и экран доходят, только когда открыт чат.",
		{"ok", "ask"}:  "чат при открытии передаёт только сон и тренировки",
		{"ask", "ok"}:  "чат при открытии передаёт только экран",
		{"ask", "ask"}: "Открой чат и нажми в нём «Разрешить»",
	} {
		st := withChat(heartbeatState(focus, true), now.Add(-time.Minute), access[0], access[1])
		got := PhoneAppNotices(st, PhoneAppAlerts{}, now, time.Hour, loc)
		if len(got) != 1 || !strings.HasPrefix(got[0].Text, "Focus на телефоне не выходил на связь с 12:00 (3 ч). ") || !strings.Contains(got[0].Text, want) {
			t.Errorf("%v: %+v", access, got)
			continue
		}
		if more := PhoneAppNotices(st, got[0].Next, now.Add(time.Minute), time.Hour, loc); len(more) != 0 {
			t.Errorf("%v: повтор %+v", access, more)
		}
	}
}

func TestBlindnessPointsToTheChat(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	to := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	focus := to.Add(-48 * time.Hour)
	in := func(st *PhoneAppState) DayReportInput {
		return DayReportInput{Location: loc, From: to.Add(-13 * time.Hour), To: to, PhoneApp: st, PhoneAppSilent: time.Hour}
	}

	if _, remedy := phoneBlindness(in(withChat(heartbeatState(focus, true), to.Add(-2*time.Hour), "ok", "ok"))); remedy != chatOpenRemedy {
		t.Errorf("телефон: %q", remedy)
	}
	if _, remedy := phoneBlindness(in(withChat(heartbeatState(focus, true), to.Add(-time.Minute), "ok", "ask"))); remedy != chatAllowRemedy {
		t.Errorf("экран без разрешения: %q", remedy)
	}
	if _, remedy := bandBlindness(in(withChat(heartbeatState(focus, true), to.Add(-time.Minute), "ask", "ok")), true, loc); remedy != chatAllowRemedy {
		t.Errorf("сон и тренировки без разрешения: %q", remedy)
	}
	if reason, remedy := bandBlindness(in(withChat(heartbeatState(focus, true), to.Add(-2*time.Hour), "ok", "ok")), true, loc); remedy != chatOpenRemedy || !strings.HasPrefix(reason, "чат на телефоне открывали в ") {
		t.Errorf("чат давно не открывали: %q %q", reason, remedy)
	}
	if _, remedy := bandBlindness(in(withChat(heartbeatState(focus, true), to.Add(-time.Minute), "ok", "ok")), true, loc); remedy != openBandApp+", потом чат" {
		t.Errorf("браслет молчит при открытом чате: %q", remedy)
	}
	working := withChat(heartbeatState(to.Add(-time.Minute), true), to.Add(-time.Hour), "ok", "ok")
	if _, remedy := bandBlindness(in(working), true, loc); remedy != openBandApp {
		t.Errorf("при работающем Focus слова прежние: %q", remedy)
	}
}

func healthEvents(t *testing.T, events string) []models.DeviceEvent {
	t.Helper()
	batch, err := ParseActivityBatch(json.RawMessage(`{"chat_id":1,"device_id":"PKX110","to":"2026-12-28T12:00:00Z","events":[`+events+`]}`), "phone", "")
	if err != nil {
		t.Fatal(err)
	}
	return batch.Events
}

const workoutBare = `{"t":"2026-12-28T02:00:00Z","kind":"workout","title":"strength_training","exercise":"strength_training","label":"Mi Fitness","end":"2026-12-28T03:10:00Z","record_id":"w1","modified_ms":5}`
const workoutMeasured = `{"t":"2026-12-28T02:00:00Z","kind":"workout","title":"strength_training","exercise":"strength_training","label":"Mi Fitness","end":"2026-12-28T03:10:00Z","record_id":"w1","modified_ms":5,"hr_avg":121,"hr_min":80,"hr_max":164,"active_kcal":412}`

func TestMeasuredPulseAndCaloriesReachTheWorkout(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	sessions := HealthSessions(healthEvents(t, workoutMeasured))
	if len(sessions) != 1 || sessions[0].Measured.HeartAvg != 121 || sessions[0].Measured.Calories() != 412 {
		t.Fatalf("тренировка: %+v", sessions)
	}
	line := workoutLine(sessions[0], loc)
	if line.HeartAvg != 121 || line.HeartMax != 164 || line.Kcal != 412 {
		t.Errorf("строка тренировки: %+v", line)
	}
	if words := line.measuredWords(); words != "пульс 121, макс. 164, 412 ккал" {
		t.Errorf("слова: %q", words)
	}
	if text := workoutsText([]WorkoutLine{line}); !strings.Contains(text, "пульс 121, макс. 164, 412 ккал") {
		t.Errorf("в тексте отчёта нет пульса: %q", text)
	}
}

func TestMeasuredValuesSurviveASenderWithoutThem(t *testing.T) {
	stale := healthEvents(t, workoutMeasured)[0]
	fresh := healthEvents(t, workoutBare)[0]
	KeepMeasured(&fresh, stale)
	if got := HealthSessions([]models.DeviceEvent{fresh})[0].Measured; got.HeartAvg != 121 || got.HeartMax != 164 || got.ActiveKcal != 412 {
		t.Errorf("значения потеряны: %+v", got)
	}
	longer := healthEvents(t, strings.Replace(workoutBare, "03:10:00Z", "03:40:00Z", 1))[0]
	KeepMeasured(&longer, stale)
	if got := HealthSessions([]models.DeviceEvent{longer})[0].Measured; got != (Measured{}) {
		t.Errorf("у изменённой тренировки старые значения чужие: %+v", got)
	}
}

func TestHealthRecordsAloneAreNotScreenCoverage(t *testing.T) {
	batch, err := ParseActivityBatch(json.RawMessage(`{"chat_id":1,"device_id":"PKX110","to":"2026-12-28T12:00:00Z","events":[`+workoutBare+`]}`), "phone", "")
	if err != nil || !batch.CoveredUntil.IsZero() {
		t.Errorf("сон и тренировки не говорят, что экран известен: %v %v", batch.CoveredUntil, err)
	}
}
