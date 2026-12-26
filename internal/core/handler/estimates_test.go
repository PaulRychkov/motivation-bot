package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (f *fakeService) OpenEstimate(_ context.Context, _ int64, record string) (models.OpenEstimate, bool, error) {
	return models.OpenEstimate{Record: record}, record != "", nil
}

func TestTheAskedRecordReachesTheService(t *testing.T) {
	_, r := setup(t)
	for path, want := range map[string]string{
		"/internal/v1/estimates/42/open":                 `"found":false`,
		"/internal/v1/estimates/42/open?record=2b3c4d5e": `"record":"2b3c4d5e"`,
	} {
		w := doRequest(r, http.MethodGet, path, "")
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}
