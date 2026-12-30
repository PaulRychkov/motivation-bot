package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

const testToken = "secret"

type stand struct {
	url  string
	hub  *Hub
	sent []contracts.TgUpdate
	core []string
}

func newStand(t *testing.T) *stand {
	t.Helper()
	s := &stand{hub: NewHub()}
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.core = append(s.core, r.Method+" "+r.URL.String()+" "+string(raw))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/internal/v1/messages/") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"m2"}`))
		case strings.HasPrefix(r.URL.Path, "/internal/v1/messages/"):
			_, _ = w.Write([]byte(`{"messages":[{"id":"m1"}]}`))
		case strings.HasPrefix(r.URL.Path, "/internal/v1/runs/"):
			_, _ = w.Write([]byte(`{"runs":[{"id":"r1"}]}`))
		case strings.HasPrefix(r.URL.Path, "/internal/v1/attachments/") && r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"a1"}`))
		case strings.HasPrefix(r.URL.Path, "/internal/v1/attachments/"):
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("ETag", `"a1"`)
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader("PK apk"))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	t.Cleanup(core.Close)
	server := &Server{
		Core: core.URL, ChatID: 42, Token: testToken, Hub: s.hub, Log: zap.NewNop(), HTTP: core.Client(), Origins: []string{"http://wails.localhost"},
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Чат</title>")}, "assets/app.js": {Data: []byte("1")}},
		Send: func(upd contracts.TgUpdate) error {
			s.sent = append(s.sent, upd)
			return nil
		},
	}
	front := httptest.NewServer(server.Router())
	t.Cleanup(front.Close)
	s.url = front.URL
	return s
}

func (s *stand) do(t *testing.T, method, path, token, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestTheChatIsClosedWithoutTheKey(t *testing.T) {
	s := newStand(t)
	for _, token := range []string{"", "wrong"} {
		for _, path := range []string{"/api/threads", "/chat/api/threads/dialog", "/api/events", "/api/attachments/x"} {
			if status, _ := s.do(t, http.MethodGet, path, token, ""); status != http.StatusUnauthorized {
				t.Errorf("%s with the key %q: %d", path, token, status)
			}
		}
	}
	if len(s.core) != 0 {
		t.Errorf("the bot was asked: %v", s.core)
	}
	if status, _ := s.do(t, http.MethodGet, "/api/threads?token="+testToken, "", ""); status != http.StatusOK {
		t.Errorf("the key in the address: %d", status)
	}
}

func TestThePageIsServedUnderBothRoots(t *testing.T) {
	s := newStand(t)
	for path, want := range map[string]int{"/": 200, "/chat/": 200, "/chat": 200, "/chat/assets/app.js": 200, "/chat/nothing": 404} {
		if status, _ := s.do(t, http.MethodGet, path, "", ""); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

func TestAThreadHoldsItsRunsAndOnlyTheDialogHasMessages(t *testing.T) {
	s := newStand(t)
	_, dialog := s.do(t, http.MethodGet, "/chat/api/threads/dialog?before=2026-12-14T10:00:00Z", testToken, "")
	_, watch := s.do(t, http.MethodGet, "/api/threads/watch", testToken, "")
	if dialog != `{"runs":[{"id":"r1"}],"messages":[{"id":"m1"}],"more":false}` || watch != `{"runs":[{"id":"r1"}],"messages":[],"more":false}` {
		t.Errorf("dialog %s, watch %s", dialog, watch)
	}
	if len(s.core) != 3 || !strings.Contains(s.core[1], "thread=dialog") || !strings.Contains(s.core[1], "before=2026-12-14T10") {
		t.Errorf("asked %v", s.core)
	}
	if status, _ := s.do(t, http.MethodGet, "/api/threads/unknown", testToken, ""); status != http.StatusNotFound {
		t.Errorf("an unknown thread: %d", status)
	}
}

func TestOnlyWhatIsNewInTheDialogCanBeAsked(t *testing.T) {
	s := newStand(t)
	_, news := s.do(t, http.MethodGet, "/chat/api/threads/dialog?limit=10&from=2026-12-30T01:02:03.456Z", testToken, "")
	if news != `{"runs":[],"messages":[{"id":"m1"}],"more":false}` {
		t.Errorf("news %s", news)
	}
	if len(s.core) != 1 || !strings.Contains(s.core[0], "/messages/42?from=2026-12-30T01") || !strings.Contains(s.core[0], "limit=10") {
		t.Errorf("asked %v", s.core)
	}
}

func TestAFullPageTellsThatThereIsMore(t *testing.T) {
	s := newStand(t)
	_, page := s.do(t, http.MethodGet, "/api/threads/watch?limit=1", testToken, "")
	if page != `{"runs":[{"id":"r1"}],"messages":[],"more":true}` {
		t.Errorf("a full page: %s", page)
	}
	_, page = s.do(t, http.MethodGet, "/api/threads/watch?limit=nonsense", testToken, "")
	if !strings.Contains(page, `"more":false`) || !strings.Contains(s.core[1], "limit=40") {
		t.Errorf("a broken limit: %s, asked %v", page, s.core)
	}
}

func TestARunIsOpenedWholeAndAPictureComesSmall(t *testing.T) {
	s := newStand(t)
	for _, path := range []string{"/api/runs/r7", "/chat/api/attachments/a1?size=thumb", "/api/attachments/a1"} {
		if status, _ := s.do(t, http.MethodGet, path, testToken, ""); status != http.StatusOK && status != http.StatusCreated {
			t.Fatalf("%s: %d", path, status)
		}
	}
	want := []string{
		"GET /internal/v1/runs/42/r7 ",
		"GET /internal/v1/attachments/a1?size=thumb ",
		"GET /internal/v1/attachments/a1 ",
	}
	if !slices.Equal(s.core, want) {
		t.Errorf("asked %v", s.core)
	}
}

func TestAMessageOfTheAppReachesTheBot(t *testing.T) {
	s := newStand(t)
	status, _ := s.do(t, http.MethodPost, "/api/messages", testToken, `{"text":" обед ","attachments":["7274b5ab-0000-4000-8000-000000000000"]}`)
	if status != http.StatusAccepted || len(s.sent) != 1 {
		t.Fatalf("%d, sent %+v", status, s.sent)
	}
	if m := s.sent[0]; m.Text != "обед" || m.ChatID != 42 || m.Channel != contracts.ChannelApp || len(m.Attachments) != 1 || m.MessageID != 0 {
		t.Errorf("sent %+v", m)
	}
	for _, body := range []string{`{"text":"  "}`, `{`, `{"text":"` + strings.Repeat("я", textLimit+1) + `"}`} {
		if status, _ := s.do(t, http.MethodPost, "/api/messages", testToken, body); status < 400 {
			t.Errorf("%.20s: %d", body, status)
		}
	}
}

func TestOnlyPicturesAreTaken(t *testing.T) {
	s := newStand(t)
	if status, _ := s.do(t, http.MethodPost, "/api/attachments", testToken, "hello"); status != http.StatusUnsupportedMediaType {
		t.Errorf("text: %d", status)
	}
	if status, body := s.do(t, http.MethodPost, "/api/attachments", testToken, "\xff\xd8\xff\xe0 picture"); status != http.StatusCreated || body != `{"id":"a1"}` {
		t.Errorf("a picture: %d %s", status, body)
	}
}

func TestAFileReachesTheDialogAsALinkThatOnlyItsKeyOpens(t *testing.T) {
	s := newStand(t)
	status, body := s.do(t, http.MethodPost, "/chat/api/files?name=tasks-1.0.13.apk&caption=%D0%97%D0%B0%D0%B4%D0%B0%D1%87%D0%B8+1.0.13", testToken, "PK apk")
	if status != http.StatusCreated {
		t.Fatalf("upload: %d %s", status, body)
	}
	var out struct {
		Link string `json:"link"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || !strings.HasPrefix(out.Link, s.url+"/chat/files/a1/tasks-1.0.13.apk?key=") {
		t.Fatalf("link %q %v", out.Link, err)
	}
	stored, posted := s.core[len(s.core)-2], s.core[len(s.core)-1]
	if !strings.HasPrefix(stored, "POST /internal/v1/attachments/42 PK apk") {
		t.Errorf("stored %q", stored)
	}
	if !strings.HasPrefix(posted, "POST /internal/v1/messages/42 ") || !strings.Contains(posted, `"origin":"background"`) || !strings.Contains(posted, "Задачи 1.0.13\\n"+out.Link) {
		t.Errorf("posted %q", posted)
	}

	resp, err := http.Get(out.Link)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Disposition") != `attachment; filename="tasks-1.0.13.apk"` ||
		resp.Header.Get("Content-Type") != "application/vnd.android.package-archive" || len(raw) == 0 {
		t.Errorf("download: %d %v %q", resp.StatusCode, resp.Header, raw)
	}
	for _, wrong := range []string{
		strings.Replace(out.Link, "key=", "key=0", 1),
		strings.Replace(out.Link, "tasks-1.0.13.apk", "other.apk", 1),
		strings.Replace(out.Link, "/a1/", "/a2/", 1),
	} {
		if status, _ := s.do(t, http.MethodGet, strings.TrimPrefix(wrong, s.url), "", ""); status != http.StatusNotFound {
			t.Errorf("%s: %d", wrong, status)
		}
	}
	for _, bad := range []string{"/api/files?name=../x.apk&caption=x", "/api/files?name=x.apk", "/api/files?name=x.apk&caption=x"} {
		if status, _ := s.do(t, http.MethodPost, bad, testToken, ""); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
	if status, _ := s.do(t, http.MethodPost, "/api/files?name=x.apk&caption=x", "", "PK"); status != http.StatusUnauthorized {
		t.Errorf("without the key: %d", status)
	}
}

func TestABrokenDownloadGoesOnFromWhereItStopped(t *testing.T) {
	s := newStand(t)
	server := &Server{Token: testToken}
	link := s.url + "/chat/files/a1/x.apk?key=" + server.fileKey("a1", "x.apk")
	for name, tc := range map[string]struct {
		asked  map[string]string
		status int
		body   string
		part   string
	}{
		"whole":           {nil, http.StatusOK, "PK apk", ""},
		"the rest":        {map[string]string{"Range": "bytes=3-"}, http.StatusPartialContent, "apk", "bytes 3-5/6"},
		"the same file":   {map[string]string{"Range": "bytes=3-", "If-Range": `"a1"`}, http.StatusPartialContent, "apk", "bytes 3-5/6"},
		"another file":    {map[string]string{"Range": "bytes=3-", "If-Range": `"b2"`}, http.StatusOK, "PK apk", ""},
		"past the end":    {map[string]string{"Range": "bytes=60-"}, http.StatusRequestedRangeNotSatisfiable, "", "bytes */6"},
		"already on hand": {map[string]string{"If-None-Match": `"a1"`}, http.StatusNotModified, "", ""},
	} {
		req, err := http.NewRequest(http.MethodGet, link, nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range tc.asked {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.status || resp.Header.Get("Content-Range") != tc.part || (tc.body != "" && string(raw) != tc.body) {
			t.Errorf("%s: %d %q %q", name, resp.StatusCode, resp.Header.Get("Content-Range"), raw)
		}
		if tc.body != "" && resp.Header.Get("Accept-Ranges") != "bytes" {
			t.Errorf("%s: a download cannot be resumed", name)
		}
	}
}

func TestABigFileComesInPartsAndIsStoredWhole(t *testing.T) {
	s := newStand(t)
	base := "/api/files?name=pomodoro-1.0.16.apk&caption=x&base=https%3A%2F%2Fchat.example%2Fchat%2F&upload=a1b2c3d4e5&parts=3&part="
	for _, part := range []string{"2", "0"} {
		if status, body := s.do(t, http.MethodPost, base+part, testToken, "["+part+"]"); status != http.StatusAccepted {
			t.Fatalf("part %s: %d %s", part, status, body)
		}
	}
	if len(s.core) != 0 {
		t.Fatalf("a part reached the bot before the file was whole: %v", s.core)
	}
	if status, body := s.do(t, http.MethodPost, base+"1", testToken, "[1]"); status != http.StatusCreated || !strings.Contains(body, `"link":"https://chat.example/chat/files/a1/pomodoro-1.0.16.apk?key=`) {
		t.Fatalf("last part: %d %s", status, body)
	}
	if !strings.HasPrefix(s.core[0], "POST /internal/v1/attachments/42 [0][1][2]") {
		t.Errorf("stored %q", s.core[0])
	}
	for _, bad := range []string{"&upload=short&parts=2&part=0", "&upload=a1b2c3d4e5&parts=2&part=2", "&upload=a1b2c3d4e5&parts=40&part=0"} {
		if status, _ := s.do(t, http.MethodPost, "/api/files?name=x.apk&caption=x"+bad, testToken, "PK"); status != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

func TestAFormIsPressedInTheApp(t *testing.T) {
	s := newStand(t)
	if status, _ := s.do(t, http.MethodPost, "/api/forms/f1/press", testToken, `{"act":"g0"}`); status != http.StatusOK {
		t.Fatal(status)
	}
	if s.core[0] != `POST /internal/v1/forms/42/f1/press?channel=app {"act":"g0"}` {
		t.Errorf("asked %s", s.core[0])
	}
}

func TestAFormIsOpenedByAButton(t *testing.T) {
	s := newStand(t)
	for _, kind := range []string{"meal", "workout"} {
		if status, _ := s.do(t, http.MethodPost, "/api/forms", testToken, `{"kind":"`+kind+`"}`); status != http.StatusOK {
			t.Fatalf("%s: %d", kind, status)
		}
	}
	want := []string{
		`POST /internal/v1/forms/42?channel=app {"kind":"meal","meal":{}}`,
		`POST /internal/v1/forms/42?channel=app {"kind":"workout","workout":{"ask":true}}`,
	}
	if !slices.Equal(s.core, want) {
		t.Errorf("asked %v", s.core)
	}
	if status, _ := s.do(t, http.MethodPost, "/api/forms", testToken, `{"kind":"choice"}`); status != http.StatusBadRequest {
		t.Errorf("a question of the bot opened by hand: %d", status)
	}
}

func TestEventsArriveLive(t *testing.T) {
	s := newStand(t)
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/chat/api/events?token="+testToken, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		switch line := lines.Text(); {
		case line == "event: ready":
			s.hub.Publish([]byte(`{"type":"run"}`))
		case strings.HasPrefix(line, "data: {\"type\""):
			var ev struct{ Type string }
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) != nil || ev.Type != "run" {
				t.Fatalf("got %s", line)
			}
			return
		}
	}
	t.Fatal("no event arrived")
}

func TestASlowViewerIsDropped(t *testing.T) {
	hub := NewHub()
	events, leave := hub.Join()
	for range backlog + 1 {
		hub.Publish([]byte("x"))
	}
	leave()
	n := 0
	for range events {
		n++
	}
	if n != backlog {
		t.Errorf("%d events", n)
	}
}

func TestAReplyInTheAppNamesItsMessage(t *testing.T) {
	s := newStand(t)
	status, _ := s.do(t, http.MethodPost, "/api/messages", testToken, `{"text":"да","reply_to":"7274b5ab-0000-4000-8000-000000000000"}`)
	if status != http.StatusAccepted || len(s.sent) != 1 || s.sent[0].ReplyTo != "7274b5ab-0000-4000-8000-000000000000" {
		t.Fatalf("%d, sent %+v", status, s.sent)
	}
	if status, _ := s.do(t, http.MethodPost, "/api/messages", testToken, `{"text":"да","reply_to":"abc"}`); status != http.StatusBadRequest {
		t.Errorf("a bad message id: %d", status)
	}
}
