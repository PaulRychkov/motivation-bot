package tools

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

func TestAShiftForOneDayLeavesTheUsualTimeAlone(t *testing.T) {
	var writes []string
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.URL.Path+" "+string(body))
		}
		if r.URL.Path == "/internal/v1/once/1" {
			_, _ = io.WriteString(w, `{"date":"2026-12-16","times":{"morning_plan":540}}`)
			return
		}
		_, _ = io.WriteString(w, `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200}`)
	}))
	t.Cleanup(core.Close)
	now := func() time.Time { return time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC) }
	out := run(t, NewCoreTools(coreclient.New(core.URL), 1, now), "update_profile", `{"morning_plan":"09:00","only_on":"завтра"}`)

	if len(writes) != 1 || writes[0] != `POST /internal/v1/once/1 {"date":"2026-12-16","times":{"morning_plan":540}}` {
		t.Fatalf("разовое время уходит отдельно, профиль не меняется: %q", writes)
	}
	for _, want := range []string{"только на 16.12", "утренний план в 09:00", "в другие дни без изменений", `"morning_plan":"06:00"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("нет %q: %s", want, out)
		}
	}
}

func TestOnlyTheScheduledMessagesMoveForOneDay(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if _, _, err := OnceRequest([]byte(`{"only_on":"завтра","default_tone":"strict"}`), now); err == nil {
		t.Fatal("тон на один день не задаётся")
	}
	if _, _, err := OnceRequest([]byte(`{"only_on":"завтра"}`), now); err == nil {
		t.Fatal("без времени менять нечего")
	}
	off, ok, err := OnceRequest([]byte(`{"only_on":"2026-12-16","evening_review":"нет"}`), now)
	if err != nil || !ok || off.Date != "2026-12-16" || off.Times["evening_review"] != nil || len(off.Times) != 1 {
		t.Fatalf("«нет» снимает разовое время: %+v %v %v", off, ok, err)
	}
	if _, ok, err := OnceRequest([]byte(`{"morning_plan":"09:00"}`), now); ok || err != nil {
		t.Fatalf("без only_on это постоянная настройка: %v %v", ok, err)
	}
}
