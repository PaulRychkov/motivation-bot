package studyclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrief(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"день с уроком", http.StatusOK, `{"date":"2026-12-22","minutes":25,"answers":34,"lessons":["Горутины"],"cards":5,"week":{"done":3,"goal":5,"streak":2}}`, ""},
		{"чужой ключ", http.StatusUnauthorized, `{"error":"нужен ключ"}`, "study 401"},
		{"не JSON", http.StatusOK, `<html>`, "parse study response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/brief" || r.URL.Query().Get("date") != "2026-12-22" || r.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("запрос %s, ключ %q", r.URL, r.Header.Get("Authorization"))
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			brief, err := New(srv.URL, "secret").Brief(context.Background(), "2026-12-22")
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("ошибка %v, ожидалась %q", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if brief.Minutes != 25 || brief.Answers != 34 || len(brief.Lessons) != 1 || brief.Week != (Week{Done: 3, Goal: 5, Streak: 2}) {
				t.Fatalf("получено %+v", brief)
			}
		})
	}
	if New("", "secret") != nil {
		t.Fatal("без адреса клиента нет")
	}
}
