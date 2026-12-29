package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

func TestTheProfileListsEveryMessageTheBotSends(t *testing.T) {
	_, core := newFake(t, map[string]string{
		"GET /api/v1/profiles/1": `{"timezone":"Europe/Moscow","morning_plan_min":360,"evening_review_min":1200}`,
		"GET /internal/v1/own-messages/1": `{"kinds":[{"kind":"morning_plan","when":"каждый день в 06:00"},
			{"kind":"evening_review","not_sent":"вместо него отчёт"},{"kind":"event_question","when":"в начале дела","off":true}],
			"snoozed":[{"task_id":"prep","title":"Сборы","until":"2026-03-02T04:02:00Z"}]}`,
	})
	out := run(t, NewCoreTools(coreclient.New(core.URL), 1, time.Now), "get_profile", `{}`)
	for _, want := range []string{`"what":"утренний план"`, `"change":"перенести — update_profile morning_plan"`, `"not_sent":"вместо него отчёт"`,
		`"off":true`, `"postponed":["«Сборы» до 07:02"]`} {
		if !strings.Contains(out, want) {
			t.Fatalf("нет %s: %s", want, out)
		}
	}
	if strings.Contains(out, `"evening_review":"20:00"`) {
		t.Fatalf("a review that is never sent has no time: %s", out)
	}
}
