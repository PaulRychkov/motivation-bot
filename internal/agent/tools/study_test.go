package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestStudyOverview(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String()+" "+r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"date":"2026-12-22","minutes":25,"cards":5,"links":{"pomodoro":true},"stale":2,"week":{"weak":[{"title":"Каналы"}]}}`))
	}))
	defer srv.Close()
	now := func() time.Time { return time.Date(2026, 12, 22, 20, 0, 0, 0, time.UTC) }
	s := NewStudyTools(srv.URL, "secret", now)
	for _, args := range []string{``, `{"date":"вчера"}`} {
		out, handled, err := s.Execute(context.Background(), "study_overview", json.RawMessage(args))
		if err != nil || !handled {
			t.Fatalf("%s: %v, %v", args, handled, err)
		}
		if !strings.Contains(out, "Каналы") || strings.Contains(out, "links") || strings.Contains(out, "stale") {
			t.Errorf("%s: %s", args, out)
		}
	}
	want := "/api/v1/brief Bearer secret|/api/v1/brief?date=2026-12-21 Bearer secret"
	if got := strings.Join(asked, "|"); got != want {
		t.Errorf("запросы %q, ожидались %q", got, want)
	}
}

func TestPhoneLimitInProfile(t *testing.T) {
	for _, tc := range []struct {
		args string
		want any
		ok   bool
	}{{`{"phone_limit_minutes":60}`, 60, true}, {`{"phone_limit_minutes":0}`, nil, true}, {`{"phone_limit_minutes":"нет"}`, nil, true}, {`{"phone_limit_minutes":-5}`, nil, false}} {
		patch, err := ProfilePatch(json.RawMessage(tc.args), models.ChatProfile{Timezone: "UTC"}, time.Now())
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.args, err)
		}
		if tc.ok && patch["phone_limit_min"] != tc.want {
			t.Errorf("%s: %v", tc.args, patch)
		}
	}
	limit := 60
	if v := ProfileView(models.ChatProfile{PhoneLimitMin: &limit}); v["phone_limit_minutes"] != 60 {
		t.Errorf("лимит не виден в профиле: %v", v)
	}
}
