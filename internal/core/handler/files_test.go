package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var storedID = uuid.MustParse("5b3ffb65-0000-4000-8000-000000000001")

func (f *fakeService) OpenAttachment(_ context.Context, id uuid.UUID) (models.StoredFile, error) {
	if id != storedID {
		return models.StoredFile{}, models.ErrNotFound
	}
	return models.StoredFile{ID: id, Mime: "application/vnd.android.package-archive", CreatedAt: time.Now(), Content: strings.NewReader("PK package")}, nil
}

func TestAStoredFileCanBeTakenInParts(t *testing.T) {
	_, r := setup(t)
	ask := func(path, part string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if part != "" {
			req.Header.Set("Range", part)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	path := "/internal/v1/attachments/" + storedID.String()
	whole := ask(path, "")
	if whole.Code != http.StatusOK || whole.Body.String() != "PK package" || whole.Header().Get("Content-Type") != "application/vnd.android.package-archive" ||
		whole.Header().Get("ETag") == "" || whole.Header().Get("Content-Length") != "10" {
		t.Errorf("the whole file: %d %v %q", whole.Code, whole.Header(), whole.Body)
	}
	if rest := ask(path, "bytes=3-"); rest.Code != http.StatusPartialContent || rest.Body.String() != "package" {
		t.Errorf("the rest: %d %q", rest.Code, rest.Body)
	}
	if missing := ask("/internal/v1/attachments/"+uuid.NewString(), ""); missing.Code != http.StatusNotFound {
		t.Errorf("a missing file: %d", missing.Code)
	}
}
