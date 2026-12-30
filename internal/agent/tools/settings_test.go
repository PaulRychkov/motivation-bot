package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

func TestASettingChangeSaysWhatItWasAndThatItStays(t *testing.T) {
	_, core := newFake(t, map[string]string{
		"GET /api/v1/profiles/1":   `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200}`,
		"PATCH /api/v1/profiles/1": `{"timezone":"Europe/Moscow","morning_plan_min":540,"evening_review_min":1200}`,
	})
	out := run(t, NewCoreTools(coreclient.New(core.URL), 1, time.Now), "update_profile", `{"morning_plan":"09:00"}`)
	if !strings.Contains(out, "morning_plan: 06:00 → 09:00") || !strings.Contains(out, "постоянная настройка") {
		t.Fatalf("прежнее и новое значение, и что это навсегда: %s", out)
	}

	_, reporting := newFake(t, map[string]string{
		"GET /api/v1/profiles/1":          `{"timezone":"Asia/Tokyo","morning_plan_min":360,"evening_review_min":1200}`,
		"PATCH /api/v1/profiles/1":        `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200}`,
		"GET /internal/v1/own-messages/1": `{"kinds":[{"kind":"evening_review","not_sent":"вместо него отчёт"},{"kind":"day_report","when":"каждый день в 22:00"}]}`,
	})
	out = run(t, NewCoreTools(coreclient.New(reporting.URL), 1, time.Now), "update_profile", `{"timezone":"Europe/Moscow"}`)
	if strings.Contains(out, "20:00") || !strings.Contains(out, "каждый день в 22:00") {
		t.Fatalf("the saved profile names only what is really sent: %s", out)
	}

	_, timer := newFake(t, map[string]string{
		"GET /api/v1/settings": `{"focus_duration_seconds":1500,"day_start_minutes":360,"day_end_minutes":1200}`,
		"PUT /api/v1/settings": `{"focus_duration_seconds":1500,"day_start_minutes":540,"day_end_minutes":1200}`,
	})
	out = run(t, NewPomodoroTools(timer.URL, nil, time.Now), "pomodoro_update_settings", `{"day_start":"09:00"}`)
	if !strings.Contains(out, "day_start: 06:00 → 09:00") || !strings.Contains(out, "постоянная настройка") || strings.Contains(out, "focus_minutes: ") {
		t.Fatalf("изменилось только начало дня: %s", out)
	}
}

func TestTheSentDayRatingLeadsTheAnswer(t *testing.T) {
	raw := []byte(`{"report":{"date":"2026-12-11","score":8,"score_parts":[{"key":"volume"}]},"message":"свежий текст",
		"sent":{"at":"12.12 в 00:05","text":"отправленный текст","score":"7,3 из 10","score_now":"8 из 10","added":["тренировка"]}}`)
	out := CompactDayReport(raw)
	for _, want := range []string{`"score":"7,3 из 10"`, `"score_now":"8 из 10"`, `"message":"отправленный текст"`, `"only_now":["тренировка"]`, `"score_parts_now"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("нет %s: %s", want, out)
		}
	}
}

func TestQuietHoursAreSavedWithWhatTheyHide(t *testing.T) {
	_, core := newFake(t, map[string]string{
		"GET /api/v1/profiles/1":          `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200}`,
		"PATCH /api/v1/profiles/1":        `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200,"quiet_start_min":1380,"quiet_end_min":480}`,
		"GET /internal/v1/own-messages/1": `{"kinds":[],"quieted":["утренний план в 06:00 — придёт только после 08:00"]}`,
	})
	desk := NewCoreTools(coreclient.New(core.URL), 1, time.Now)
	if out := run(t, desk, "update_profile", `{"quiet_start":"23:00","quiet_end":"08:00"}`); !strings.Contains(out, quietedWords+"утренний план в 06:00") {
		t.Errorf("the hidden plan is not named: %s", out)
	}
	if out := run(t, desk, "update_profile", `{"evening_review":"20:00"}`); strings.Contains(out, quietedWords) {
		t.Errorf("told without a change of quiet hours: %s", out)
	}
}
