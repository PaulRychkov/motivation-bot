package coreclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnOpenEstimateIsAskedByItsRecordWhenOneIsNamed(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String())
		_, _ = w.Write([]byte(`{"found":true,"estimate":{"record":"2b3c4d5e"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL)
	for _, record := range []string{"", "2b3c4d5e"} {
		if open, found, err := c.OpenEstimate(context.Background(), 42, record); err != nil || !found || open.Record != "2b3c4d5e" {
			t.Fatalf("%+v %v %v", open, found, err)
		}
	}
	if len(asked) != 2 || asked[0] != "/internal/v1/estimates/42/open" || asked[1] != "/internal/v1/estimates/42/open?record=2b3c4d5e" {
		t.Errorf("%q", asked)
	}
}
