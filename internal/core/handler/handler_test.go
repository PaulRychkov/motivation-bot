package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const testIngestToken = "phone-secret"

type fakeService struct {
	AgentStore
	profiles  map[int64]models.ChatProfile
	outcomes  map[uuid.UUID]string
	dialog    []models.DialogMessage
	pingUsed  int
	suppress  bool
	created   []models.AgentInterventionRequest
	pingLimit int
	ingested  [][]byte
	ingestErr error
}

func newFakeService() *fakeService {
	return &fakeService{
		profiles:  map[int64]models.ChatProfile{},
		outcomes:  map[uuid.UUID]string{},
		pingLimit: 3,
	}
}

func (f *fakeService) EnsureProfile(_ context.Context, chatID int64) (models.ChatProfile, bool, error) {
	if p, ok := f.profiles[chatID]; ok {
		return p, false, nil
	}
	p := models.ChatProfile{ID: uuid.New(), ChatID: chatID, Timezone: "Europe/Moscow", DefaultTone: models.ToneNeutral}
	f.profiles[chatID] = p
	return p, true, nil
}

func (f *fakeService) ProfileByChatID(_ context.Context, chatID int64) (models.ChatProfile, error) {
	p, ok := f.profiles[chatID]
	if !ok {
		return p, models.ErrNotFound
	}
	return p, nil
}

func (f *fakeService) UpdateProfile(_ context.Context, chatID int64, patch map[string]any) (models.ChatProfile, error) {
	p, ok := f.profiles[chatID]
	if !ok {
		return p, models.ErrNotFound
	}
	updates, err := logic.ValidateProfilePatch(patch)
	if err != nil {
		return p, err
	}
	if tz, ok := updates["timezone"].(string); ok {
		p.Timezone = tz
	}
	f.profiles[chatID] = p
	return p, nil
}

func (f *fakeService) Interventions(context.Context, int64, int) ([]models.Intervention, error) {
	return nil, nil
}

func (f *fakeService) PendingInterventions(context.Context, int64) ([]models.Intervention, error) {
	return nil, nil
}

func (f *fakeService) SetInterventionOutcome(_ context.Context, id uuid.UUID, outcome string) error {
	f.outcomes[id] = outcome
	return nil
}

func (f *fakeService) CreateAgentIntervention(_ context.Context, in models.AgentInterventionRequest) (*models.Intervention, error) {
	if in.Kind != models.KindFreePing && in.Kind != models.KindQuestion {
		return nil, errors.New("kind должен быть free_ping или question")
	}
	if _, ok := f.profiles[in.ChatID]; !ok {
		return nil, models.ErrNotFound
	}
	if f.suppress || (in.Kind == models.KindFreePing && f.pingUsed >= f.pingLimit) {
		return nil, nil
	}
	if in.Kind == models.KindFreePing {
		f.pingUsed++
	}
	f.created = append(f.created, in)
	iv := models.Intervention{ID: uuid.New(), Kind: in.Kind, TriggeredBy: models.TriggerAgent}
	return &iv, nil
}

func (f *fakeService) DialogHistory(context.Context, int64, int) ([]models.DialogMessage, error) {
	return f.dialog, nil
}

func (f *fakeService) AppendDialogMessage(_ context.Context, chatID int64, in models.DialogAppend) (models.DialogMessage, error) {
	msg := models.DialogMessage{ID: uuid.New(), Role: in.Role, Content: in.Content}
	f.dialog = append(f.dialog, msg)
	return msg, nil
}

func (f *fakeService) Notes(context.Context) ([]models.AgentNote, error) { return nil, nil }

func (f *fakeService) UpsertNote(context.Context, string, json.RawMessage, *time.Time) error {
	return nil
}

func (f *fakeService) EffectivenessStats(context.Context, int64) ([]models.KindStat, error) {
	return []models.KindStat{{Kind: "free_ping", Outcome: "activated", Count: 2}}, nil
}

func (f *fakeService) IngestPhoneUsage(_ context.Context, raw []byte) (models.IngestResult, error) {
	if f.ingestErr != nil {
		return models.IngestResult{}, f.ingestErr
	}
	f.ingested = append(f.ingested, raw)
	if strings.Contains(string(raw), models.TypePhoneActivityEvents) {
		return models.IngestResult{Status: models.IngestStored, Received: 3, Stored: 2, Duplicates: 1}, nil
	}
	return models.IngestResult{Status: models.IngestAccepted}, nil
}

func (f *fakeService) PhoneAppStatus(_ context.Context, chatID int64) *logic.PhoneAppState {
	if chatID != 42 {
		return nil
	}
	return &logic.PhoneAppState{
		Heartbeat:  logic.PhoneAppHeartbeat{ChatID: 42, AppVersion: "1.0.12", Enabled: true},
		ReceivedAt: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
	}
}

func (f *fakeService) PhoneTimeline(_ context.Context, chatID int64, date string) (logic.PhoneTimeline, error) {
	if chatID != 42 {
		return logic.PhoneTimeline{}, models.ErrNotFound
	}
	return logic.PhoneTimeline{Date: date, Unlocks: 7, AppTotals: []logic.PhoneAppTotal{{Package: "com.google.android.youtube", Label: "YouTube", Category: "video", Seconds: 600}}}, nil
}

func (f *fakeService) DayReport(_ context.Context, chatID int64, date string) (logic.DayReportView, error) {
	if chatID != 42 {
		return logic.DayReportView{}, models.ErrNotFound
	}
	score := 6.5
	return logic.DayReportView{Report: logic.DayReport{Date: date, Score: &score}, Message: "Итог дня: 6,5/10"}, nil
}

func (f *fakeService) PhoneLink(context.Context, int64, string) (models.PhoneLink, error) {
	return models.PhoneLink{}, nil
}

func (f *fakeService) BotMessages(context.Context, int64) (models.BotMessages, error) {
	return models.BotMessages{}, nil
}

func (f *fakeService) SetOnce(context.Context, int64, models.OnceRequest) (models.OnceTimes, error) {
	return models.OnceTimes{}, nil
}

func (f *fakeService) Snooze(context.Context, int64, models.SnoozeRequest) (models.Snooze, error) {
	return models.Snooze{}, nil
}

func (f *fakeService) PhoneActivity(context.Context, int64) (models.PhoneActivity, error) {
	return models.PhoneActivity{TodayMinutes: 120, TodayDistractingMinutes: 45}, nil
}

func (f *fakeService) MarkEventStarted(_ context.Context, chatID int64, in models.EventStartRequest) (models.EventRun, error) {
	if chatID != 42 {
		return models.EventRun{}, models.ErrNotFound
	}
	if in.TaskID == "" && in.Title == "" {
		return models.EventRun{}, models.ErrInvalid
	}
	return models.EventRun{ChatID: chatID, TaskID: "gym", Source: models.EventRunSourceChat}, nil
}

func TestMarkEventStartedEndpoint(t *testing.T) {
	_, r := setup(t)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/internal/v1/events/42/start", strings.NewReader(`{"title":"Зал"}`)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"task_id":"gym"`) {
		t.Fatalf("старт события: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/internal/v1/events/42/start", strings.NewReader(`{}`)))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("без события должно быть 400, получено %d", w.Code)
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/internal/v1/events/7/start", strings.NewReader(`{"title":"Зал"}`)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("неизвестный chat_id должен давать 404, получено %d", w.Code)
	}
}

func (f *fakeService) DaySnapshot(_ context.Context, chatID int64) (models.DaySnapshot, error) {
	if chatID != 42 {
		return models.DaySnapshot{}, models.ErrNotFound
	}
	return models.DaySnapshot{Date: "2026-09-23", Tasks: []models.DayTask{{Title: "Английский", Kind: models.DayTaskEffort}}}, nil
}

func TestDaySnapshotEndpoint(t *testing.T) {
	_, r := setup(t)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/internal/v1/day/42", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Английский") {
		t.Fatalf("снимок дня: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/internal/v1/day/7", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("неизвестный chat_id должен давать 404, получено %d", w.Code)
	}
}

func setup(t *testing.T) (*fakeService, *gin.Engine) {
	t.Helper()
	svc := newFakeService()
	return svc, New(svc, zap.NewNop(), testIngestToken)
}

func doRequest(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestHealthz(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodGet, "/healthz", "")
	if w.Code != http.StatusOK {
		t.Fatalf("healthz = %d", w.Code)
	}
}

func TestGetProfile(t *testing.T) {
	svc, r := setup(t)
	svc.profiles[42] = models.ChatProfile{ID: uuid.New(), ChatID: 42, Timezone: "Europe/Moscow"}

	tests := []struct {
		name string
		path string
		want int
	}{
		{"существующий профиль", "/api/v1/profiles/42", http.StatusOK},
		{"несуществующий профиль", "/api/v1/profiles/99", http.StatusNotFound},
		{"невалидный chat_id", "/api/v1/profiles/abc", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := doRequest(r, http.MethodGet, tt.path, "")
			if w.Code != tt.want {
				t.Errorf("GET %s = %d, ожидалось %d: %s", tt.path, w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func TestPatchProfile(t *testing.T) {
	svc, r := setup(t)
	svc.profiles[42] = models.ChatProfile{ID: uuid.New(), ChatID: 42, Timezone: "Europe/Moscow"}

	tests := []struct {
		name string
		body string
		want int
	}{
		{"валидный patch", `{"timezone":"Asia/Yekaterinburg"}`, http.StatusOK},
		{"невалидная таймзона", `{"timezone":"Mars/Olympus"}`, http.StatusBadRequest},
		{"неизвестное поле", `{"hacker_field":1}`, http.StatusBadRequest},
		{"тихие часы только парой", `{"quiet_start_min":1320}`, http.StatusBadRequest},
		{"тихие часы парой ок", `{"quiet_start_min":1320,"quiet_end_min":420}`, http.StatusOK},
		{"недопустимый тон", `{"default_tone":"sarcastic"}`, http.StatusBadRequest},
		{"минуты вне диапазона", `{"morning_plan_min":1500}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := doRequest(r, http.MethodPatch, "/api/v1/profiles/42", tt.body)
			if w.Code != tt.want {
				t.Errorf("PATCH = %d, ожидалось %d: %s", w.Code, tt.want, w.Body.String())
			}
		})
	}

	w := doRequest(r, http.MethodPatch, "/api/v1/profiles/99", `{"timezone":"Europe/Moscow"}`)
	if w.Code != http.StatusNotFound {
		t.Errorf("PATCH несуществующего = %d, ожидалось 404", w.Code)
	}
}

func TestEnsureProfile(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodPost, "/internal/v1/profiles/ensure", `{"chat_id":42}`)
	if w.Code != http.StatusOK {
		t.Fatalf("ensure = %d: %s", w.Code, w.Body.String())
	}
	var res models.EnsureProfileResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Created || res.Profile.ChatID != 42 {
		t.Errorf("первый ensure должен создать профиль: %+v", res)
	}

	w = doRequest(r, http.MethodPost, "/internal/v1/profiles/ensure", `{"chat_id":42}`)
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if res.Created {
		t.Error("повторный ensure не должен создавать профиль")
	}

	w = doRequest(r, http.MethodPost, "/internal/v1/profiles/ensure", `{}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("ensure без chat_id = %d, ожидалось 400", w.Code)
	}
}

func TestSetOutcome(t *testing.T) {
	svc, r := setup(t)
	id := uuid.New()

	tests := []struct {
		name    string
		path    string
		body    string
		want    int
		outcome string
	}{
		{"refused ок", "/internal/v1/interventions/" + id.String() + "/outcome", `{"outcome":"refused"}`, http.StatusOK, "refused"},
		{"rescheduled ок", "/internal/v1/interventions/" + id.String() + "/outcome", `{"outcome":"rescheduled"}`, http.StatusOK, "rescheduled"},
		{"pending запрещён", "/internal/v1/interventions/" + id.String() + "/outcome", `{"outcome":"pending"}`, http.StatusBadRequest, ""},
		{"мусорный outcome", "/internal/v1/interventions/" + id.String() + "/outcome", `{"outcome":"whatever"}`, http.StatusBadRequest, ""},
		{"невалидный id", "/internal/v1/interventions/not-a-uuid/outcome", `{"outcome":"refused"}`, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := doRequest(r, http.MethodPost, tt.path, tt.body)
			if w.Code != tt.want {
				t.Errorf("POST = %d, ожидалось %d: %s", w.Code, tt.want, w.Body.String())
			}
			if tt.outcome != "" && svc.outcomes[id] != tt.outcome {
				t.Errorf("outcome = %s, ожидалось %s", svc.outcomes[id], tt.outcome)
			}
		})
	}
}

func TestPostDialog(t *testing.T) {
	_, r := setup(t)
	tests := []struct {
		name string
		body string
		want int
	}{
		{"user с текстом", `{"role":"user","content":"привет"}`, http.StatusCreated},
		{"assistant с tool_calls", `{"role":"assistant","tool_calls":[{"id":"tc1"}]}`, http.StatusCreated},
		{"tool с tool_call_id", `{"role":"tool","content":"результат","tool_call_id":"tc1"}`, http.StatusCreated},
		{"tool без tool_call_id", `{"role":"tool","content":"результат"}`, http.StatusBadRequest},
		{"user с tool_call_id", `{"role":"user","content":"x","tool_call_id":"tc1"}`, http.StatusBadRequest},
		{"tool_calls у user", `{"role":"user","content":"x","tool_calls":[{}]}`, http.StatusBadRequest},
		{"пустое сообщение", `{"role":"user"}`, http.StatusBadRequest},
		{"неизвестная роль", `{"role":"system","content":"x"}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := doRequest(r, http.MethodPost, "/internal/v1/dialog/42", tt.body)
			if w.Code != tt.want {
				t.Errorf("POST dialog = %d, ожидалось %d: %s", w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func TestCreateAgentIntervention(t *testing.T) {
	svc, r := setup(t)
	svc.profiles[42] = models.ChatProfile{ID: uuid.New(), ChatID: 42, Timezone: "Europe/Moscow", DefaultTone: models.ToneNeutral}
	svc.pingLimit = 1

	tests := []struct {
		name       string
		body       string
		suppress   bool
		want       int
		wantStatus string
	}{
		{"free_ping создаётся", `{"chat_id":42,"kind":"free_ping"}`, false, http.StatusCreated, "created"},
		{"бюджет исчерпан — suppressed", `{"chat_id":42,"kind":"free_ping"}`, false, http.StatusOK, "suppressed"},
		{"question вне бюджета", `{"chat_id":42,"kind":"question"}`, false, http.StatusCreated, "created"},
		{"тихие часы — suppressed", `{"chat_id":42,"kind":"question"}`, true, http.StatusOK, "suppressed"},
		{"недопустимый kind", `{"chat_id":42,"kind":"morning_plan"}`, false, http.StatusBadRequest, ""},
		{"незнакомый chat_id", `{"chat_id":99,"kind":"free_ping"}`, false, http.StatusNotFound, ""},
		{"без chat_id", `{"kind":"free_ping"}`, false, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc.suppress = tt.suppress
			w := doRequest(r, http.MethodPost, "/internal/v1/interventions", tt.body)
			if w.Code != tt.want {
				t.Fatalf("POST = %d, ожидалось %d: %s", w.Code, tt.want, w.Body.String())
			}
			if tt.wantStatus == "" {
				return
			}
			var res models.AgentInterventionResult
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatalf("парсинг ответа: %v", err)
			}
			if res.Status != tt.wantStatus {
				t.Errorf("status = %s, ожидалось %s", res.Status, tt.wantStatus)
			}
			if tt.wantStatus == "created" && res.Intervention == nil {
				t.Error("нет intervention в ответе")
			}
		})
	}
}

func TestPhoneAppStatus(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodGet, "/internal/v1/phone/app/42", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"app_version":"1.0.12"`) {
		t.Fatalf("phone app = %d %s", w.Code, w.Body.String())
	}
	if w := doRequest(r, http.MethodGet, "/internal/v1/phone/app/7", ""); w.Code != http.StatusNotFound {
		t.Errorf("без сигнала = %d, ожидалось 404", w.Code)
	}
}

func TestStats(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodGet, "/internal/v1/stats/effectiveness?chat_id=42", "")
	if w.Code != http.StatusOK {
		t.Fatalf("stats = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "free_ping") {
		t.Errorf("нет статистики в ответе: %s", w.Body.String())
	}
}

func ingestRequest(r *gin.Engine, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/ingest/v1/phone-usage", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestIngestPhoneUsage(t *testing.T) {
	const event = `{"specversion":"1.0","id":"e1","source":"phone","type":"phone.usage.snapshot","data":{}}`

	tests := []struct {
		name       string
		token      string
		body       string
		serviceErr error
		status     int
		stored     int
	}{
		{name: "без токена", token: "", body: event, status: http.StatusUnauthorized},
		{name: "неверный токен", token: "wrong", body: event, status: http.StatusUnauthorized},
		{name: "валидное событие", token: testIngestToken, body: event, status: http.StatusAccepted, stored: 1},
		{name: "пустое тело", token: testIngestToken, body: "", status: http.StatusBadRequest},
		{
			name:       "сервис отверг событие",
			token:      testIngestToken,
			body:       event,
			serviceErr: fmt.Errorf("%w: ожидался source=phone", models.ErrInvalid),
			status:     http.StatusBadRequest,
		},
		{
			name:       "очередь событий сбоит: телефон повторит пакет",
			token:      testIngestToken,
			body:       event,
			serviceErr: errors.New("kafka server: Tried to send a message to a replica that is not the leader for some partition"),
			status:     http.StatusServiceUnavailable,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, r := setup(t)
			svc.ingestErr = tc.serviceErr
			w := ingestRequest(r, tc.token, tc.body)
			if w.Code != tc.status {
				t.Fatalf("код %d, ожидался %d (%s)", w.Code, tc.status, w.Body.String())
			}
			if len(svc.ingested) != tc.stored {
				t.Errorf("сохранено событий %d, ожидалось %d", len(svc.ingested), tc.stored)
			}
		})
	}
}

func TestIngestPhoneActivityEvents(t *testing.T) {
	const batch = `{"specversion":"1.0","id":"b1","source":"phone","type":"phone.activity.events","subject":"PKX110","data":{"chat_id":42,"events":[]}}`
	svc, r := setup(t)
	w := ingestRequest(r, testIngestToken, batch)
	if w.Code != http.StatusOK {
		t.Fatalf("пачка событий: код %d (%s)", w.Code, w.Body.String())
	}
	var res models.IngestResult
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("ответ не JSON: %v", err)
	}
	if res.Status != models.IngestStored || res.Stored != 2 || res.Duplicates != 1 {
		t.Errorf("неожиданный результат приёма: %+v", res)
	}
	if len(svc.ingested) != 1 {
		t.Errorf("пачка должна дойти до сервиса один раз, дошла %d", len(svc.ingested))
	}

	svc.ingestErr = fmt.Errorf("%w: база недоступна", models.ErrUnavailable)
	if w := ingestRequest(r, testIngestToken, batch); w.Code != http.StatusServiceUnavailable {
		t.Errorf("сбой хранилища должен давать 503 для повтора, получено %d", w.Code)
	}

	svc.ingestErr = nil
	huge := strings.Repeat("x", maxIngestBytes+1)
	if w := ingestRequest(r, testIngestToken, huge); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("тело больше лимита должно давать 413, получено %d", w.Code)
	}
}

func TestPhoneTimelineEndpoint(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodGet, "/internal/v1/activity/42/phone?date=2026-12-10", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "YouTube") || !strings.Contains(w.Body.String(), "2026-12-10") {
		t.Fatalf("таймлайн телефона: %d %s", w.Code, w.Body.String())
	}
	if w := doRequest(r, http.MethodGet, "/internal/v1/activity/42/phone?date=10.12.2026", ""); w.Code != http.StatusBadRequest {
		t.Errorf("кривая дата должна давать 400, получено %d", w.Code)
	}
	if w := doRequest(r, http.MethodGet, "/internal/v1/activity/7/phone", ""); w.Code != http.StatusNotFound {
		t.Errorf("неизвестный chat_id должен давать 404, получено %d", w.Code)
	}
}

func TestDayReportEndpoint(t *testing.T) {
	_, r := setup(t)
	w := doRequest(r, http.MethodGet, "/internal/v1/day-report/42?date=2026-12-10", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "6,5/10") {
		t.Fatalf("отчёт о дне: %d %s", w.Code, w.Body.String())
	}
	if w := doRequest(r, http.MethodGet, "/internal/v1/day-report/42?date=bad", ""); w.Code != http.StatusBadRequest {
		t.Errorf("кривая дата должна давать 400, получено %d", w.Code)
	}
}
