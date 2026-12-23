package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
)

const (
	planOfTwo    = `{"slots":[{"idx":0,"task":{"title_snapshot":"Работа"},"done":true},{"idx":1,"task":{"title_snapshot":"Работа"}}]}`
	stateOfFive  = `{"phase":"idle","credit_today":5,"completed_today":5}`
	dayOfSession = `{"sessions":[
		{"id":"a","kind":"focus","started_at":"2026-12-23T06:00:00Z","ended_at":"2026-12-23T06:25:00Z","planned_duration_seconds":1500,"outcome":"completed"},
		{"id":"b","kind":"focus","started_at":"2026-12-23T07:00:00Z","ended_at":"2026-12-23T07:10:00Z","planned_duration_seconds":1500,"outcome":"stopped","credit_twelfths":4},
		{"id":"c","kind":"focus","started_at":"2026-12-23T08:00:00Z","ended_at":"2026-12-23T08:01:00Z","planned_duration_seconds":1500,"outcome":"stopped"},
		{"id":"d","kind":"break","started_at":"2026-12-23T06:25:00Z","ended_at":"2026-12-23T06:30:00Z","planned_duration_seconds":300,"outcome":"completed"}]}`
)

func pomodoroServer(t *testing.T, answers map[string]string) *pomoclient.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[strings.TrimPrefix(r.URL.Path, "/api/v1/")]
		if !ok {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return pomoclient.NewWithToken(srv.URL, "secret")
}

func TestPomodorosAreCountedByTheHubWhenTheLaptopIsSilent(t *testing.T) {
	from := time.Date(2026, 12, 22, 19, 0, 0, 0, time.UTC)
	hub := map[string]string{"sessions": dayOfSession}
	for name, c := range map[string]struct {
		laptop, hub map[string]string
		credit      float64
		total       int
		planLost    bool
		nothing     bool
	}{
		"the laptop answers":               {laptop: map[string]string{"plan": planOfTwo, "state": stateOfFive}, hub: hub, credit: 5, total: 2},
		"the laptop lost only the score":   {laptop: map[string]string{"plan": planOfTwo}, hub: hub, credit: 1.33, total: 2},
		"the laptop lost only the plan":    {laptop: map[string]string{"state": stateOfFive}, hub: hub, credit: 5, planLost: true},
		"the laptop is off":                {hub: hub, credit: 1.33, planLost: true},
		"the laptop is off, so is the hub": {nothing: true},
	} {
		t.Run(name, func(t *testing.T) {
			a := &App{Log: zap.NewNop(), Pomo: pomodoroServer(t, c.laptop), PomoReport: pomodoroServer(t, c.hub)}
			s, err := a.pomodoroSummary(context.Background(), from, from.Add(24*time.Hour))
			if (err != nil) != (c.planLost || c.nothing) {
				t.Errorf("error %v", err)
			}
			if c.nothing {
				if s != nil {
					t.Fatalf("an unknown score must not become a zero: %+v", s)
				}
				return
			}
			if s.Credit != c.credit || s.Total != c.total || s.PlanLost != c.planLost {
				t.Errorf("credit %v, total %d, plan lost %v; want %+v", s.Credit, s.Total, s.PlanLost, c)
			}
		})
	}
}
