package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
)

func TestSilenceForAWhileIsOneCallAndSaysWhatStillComes(t *testing.T) {
	f, core := newFake(t, map[string]string{
		"GET /api/v1/profiles/1":   `{"timezone":"Europe/Moscow"}`,
		"PATCH /api/v1/profiles/1": `{"timezone":"Europe/Moscow"}`,
	})
	s := NewCoreTools(coreclient.New(core.URL), 1, time.Now)
	out := run(t, s, "mute_nudges", `{"until":"23:59"}`)
	if !strings.Contains(out, "до 23:59 сам ничего не пишу") || !strings.Contains(out, "сам просил напомнить") || f.count("PATCH") != 1 {
		t.Fatalf("silence %s", out)
	}
	for _, d := range s.Definitions(context.Background()) {
		if d.Function.Name == "update_profile" && !strings.Contains(d.Function.Description, "mute_nudges, а не turn_off") {
			t.Fatal("update_profile must send temporary silence to mute_nudges")
		}
	}
}
