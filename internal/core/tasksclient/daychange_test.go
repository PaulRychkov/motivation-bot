package tasksclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestASkippedDayThatHasItsOwnTaskIsNotListed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[
			{"task_id":"rule","date":"2026-12-11","status":"skipped","task":{"title":"Работа"}},
			{"task_id":"copy","date":"2026-12-11","status":"pending","task":{"title":"Работа","source":"day_change","external_id":"rule:2026-12-11"}},
			{"task_id":"gym","date":"2026-12-11","status":"skipped","task":{"title":"Зал"}},
			{"task_id":"away","date":"2026-12-11","status":"pending","task":{"title":"Обед","source":"day_change","external_id":"lunch:2026-12-10"}},
			{"task_id":"lunch","date":"2026-12-11","status":"skipped","task":{"title":"Обед"}}
		]`))
	}))
	defer srv.Close()

	occs, err := New(srv.URL).Occurrences(context.Background(), "2026-12-11", "2026-12-11", "")
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, o := range occs {
		left = append(left, o["task_id"].(string))
	}
	if len(left) != 4 || left[0] != "copy" || left[1] != "gym" || left[2] != "away" || left[3] != "lunch" {
		t.Fatalf("заменённый в этот день не показывается, остальные пропуски остаются: %v", left)
	}
}
