package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/studyclient"
)

func TestDayReportTellsAboutStudy(t *testing.T) {
	answers := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(answers)
		_, _ = fmt.Fprintf(w, `{"date":%q,"minutes":25,"answers":34,"lessons":["Горутины"],"cards":0,"week":{"done":3,"goal":5,"streak":1}}`, r.URL.Query().Get("date"))
	}))
	defer srv.Close()
	a := sqliteApp(t, "")
	a.Study = studyclient.New(srv.URL, "secret")
	const line = "Учёба 25 мин: урок «Горутины», 34 ответа, на этой неделе 3 дня из 5"
	for _, status := range []int{http.StatusOK, http.StatusBadGateway} {
		answers = status
		view, err := a.DayReport(context.Background(), testChatID, "2026-12-08")
		if err != nil {
			t.Fatal(err)
		}
		if told := strings.Contains(view.Message, line); told != (status == http.StatusOK) {
			t.Errorf("ответ %d, строка об учёбе %v:\n%s", status, told, view.Message)
		}
	}
}

func TestPhoneLimitIsToldOncePerDay(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneNowDistractMin, a.Cfg.PhoneRecentDistractMin, a.Cfg.PhoneRecentWindowMin = 2, 90, 120
	a.Prod = &recordingSender{}
	ctx := context.Background()
	loc := time.FixedZone("", 5*3600)
	told := func() []models.Intervention {
		var ivs []models.Intervention
		if err := a.DB.Where("kind = ?", models.KindQuestion).Order("created_at").Find(&ivs).Error; err != nil {
			t.Fatal(err)
		}
		return ivs
	}
	today := time.Now().In(loc)
	send := func(hour, minutes int) {
		at := time.Date(today.Year(), today.Month(), today.Day(), hour, 0, 0, 0, loc).Format(time.RFC3339)
		a.evaluateDistraction(ctx, []byte(fmt.Sprintf(`{"specversion":"1.0","id":"s%d","source":"phone","type":"phone.usage.snapshot","time":%q,"data":{
			"chat_id":%d,"window_end":%q,"screen_on":true,"today":{"apps":[{"package":"com.google.android.youtube","label":"YouTube","category":"video","foreground_seconds":%d},
			{"package":"dev.rychkov.study","label":"Учёба","category":"productivity","foreground_seconds":7200}]}}}`, hour, at, testChatID, at, minutes*60)))
	}
	limit := func(v any) {
		if _, err := a.UpdateProfile(ctx, testChatID, map[string]any{"phone_limit_min": v}); err != nil {
			t.Fatal(err)
		}
	}

	send(10, 70)
	if n := len(told()); n != 0 {
		t.Fatalf("лимита нет, а сообщений %d", n)
	}
	limit(float64(75))
	send(11, 74)
	if n := len(told()); n != 0 {
		t.Fatalf("до лимита минута, а сообщений %d", n)
	}
	send(12, 80)
	send(13, 85)
	ivs := told()
	if len(ivs) != 1 {
		t.Fatalf("о лимите пишут один раз, сообщений %d", len(ivs))
	}
	if want := "Твой дневной лимит отвлечений в телефоне исчерпан: 1 ч 20 мин из 1 ч 15 мин (YouTube 1 ч 20 мин). На сегодня хватит."; ivs[0].Body != want {
		t.Errorf("текст %q, ожидался %q", ivs[0].Body, want)
	}
	limit(float64(90))
	send(14, 89)
	send(15, 95)
	if n := len(told()); n != 2 {
		t.Errorf("новый, больший лимит считается заново, сообщений %d", n)
	}
	limit(nil)
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil || p.PhoneLimitMin != nil {
		t.Errorf("лимит снят: %v, %v", p.PhoneLimitMin, err)
	}
	if raw, _ := json.Marshal(p); !strings.Contains(string(raw), `"phone_limit_min":null`) {
		t.Errorf("профиль для агента: %s", raw)
	}
}
