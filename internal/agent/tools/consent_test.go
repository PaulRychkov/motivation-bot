package tools

import (
	"testing"
	"time"
)

func TestAPomodoroStartsOnlyOnHisRequestOrConsent(t *testing.T) {
	f, timer := newFake(t, map[string]string{
		"GET /api/v1/rpc/state":        `{"phase":"idle"}`,
		"POST /api/v1/rpc/start-focus": `{"phase":"focus"}`,
		"GET /api/v1/plan":             `{}`,
		"POST /api/v1/rpc/start-next":  `{"phase":"focus"}`,
	})
	s := NewPomodoroTools(timer.URL, nil, time.Now, "что-то сегодня всё идёт тяжело", "Да, давай запускай")
	refused(t, s, "pomodoro_start", `{"label":"почта","asked":"запусти помидор"}`, "по его просьбе")
	refused(t, s, "pomodoro_start", `{"label":"почта"}`, "по его просьбе")
	if f.count("POST") != 0 {
		t.Fatal("nothing is started without his words")
	}
	run(t, s, "pomodoro_start", `{"label":"почта","asked":"да давай"}`)
	if f.count("POST") != 1 {
		t.Fatal("his consent starts the timer")
	}
}
