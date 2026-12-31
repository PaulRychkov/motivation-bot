package run

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	bot "github.com/PaulRychkov/motivation-bot"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const testChat = 77

type script struct {
	mu       sync.Mutex
	answers  []openrouter.Message
	asked    []openrouter.ChatRequest
	judge    func(matter string) string
	seen     string
	found    string
	looks    []openrouter.ChatRequest
	searches []openrouter.ChatRequest
	weighed  []openrouter.ChatRequest
	checks   []string
	during   func()
	refuse   error
}

const approved = `{"asks":[{"what":"просьба","done":true}]}`

func undone(what string) string {
	return fmt.Sprintf(`{"asks":[{"what":%q,"by":"call","done":false}]}`, what)
}

var sheetRow = regexp.MustCompile(`(?m)^\d+\. `)

func usualPortions(sheet string) string {
	rows := make([]string, len(sheetRow.FindAllString(sheet, -1)))
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"n":%d,"grams":150,"kcal100":200,"protein100":10,"fat100":10,"carbs100":17,"kcal":300,"why":"обычная порция"}`, i+1)
	}
	return `{"items":[` + strings.Join(rows, ",") + `]}`
}

func (s *script) gate(in openrouter.ChatRequest) (string, bool) {
	matter := in.Messages[len(in.Messages)-1].Content
	if strings.HasPrefix(in.Messages[0].Content, "Ты нутрициолог") {
		s.weighed = append(s.weighed, in)
		return usualPortions(matter), true
	}
	if strings.HasPrefix(in.Messages[0].Content, "Ты смотришь фото для помощника") {
		s.looks = append(s.looks, in)
		return s.seen, true
	}
	if strings.HasPrefix(in.Messages[0].Content, "Ты ищешь в интернете для помощника") {
		s.searches = append(s.searches, in)
		return s.found, true
	}
	if !strings.HasPrefix(in.Messages[0].Content, "Ты проверяешь черновик ответа помощника") {
		return "", false
	}
	s.checks = append(s.checks, "judge")
	if s.judge != nil {
		return s.judge(matter), true
	}
	return approved, true
}

func (s *script) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if text, mine := s.gate(in); mine {
		return openrouter.Message{Role: models.RoleAssistant, Content: text}, nil
	}
	s.asked = append(s.asked, in)
	if s.during != nil {
		s.during()
	}
	if s.refuse != nil {
		return openrouter.Message{}, s.refuse
	}
	if len(s.answers) == 0 {
		return openrouter.Message{}, context.DeadlineExceeded
	}
	next := s.answers[0]
	s.answers = s.answers[1:]
	next.Role = models.RoleAssistant
	return next, nil
}

func toolCall(name, args string) openrouter.Message {
	return openrouter.Message{ToolCalls: []openrouter.ToolCall{{Type: "function", Function: openrouter.ToolCallFunction{Name: name, Arguments: args}}}}
}

type fakeCore struct {
	mu       sync.Mutex
	history  []models.DialogMessage
	appended []models.DialogAppend
	journal  models.Journal
	runs     []models.AgentRun
	steps    []models.AgentStep
	ends     []models.RunFinish
	sent     []models.OutgoingMessage
	edits    map[string]string
	forms    []models.FormOpening
	orders   []models.Order
	day      models.DaySnapshot
	meal     *models.OpenEstimate
	deaf     bool
}

func (f *fakeCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	read := func(v any) { _ = json.NewDecoder(r.Body).Decode(v) }
	path := r.URL.Path
	switch {
	case strings.Contains(path, "/orders/") && r.Method == http.MethodPut:
		var in models.Order
		read(&in)
		reply(f.saveOrder(in))
	case strings.HasSuffix(path, "/latest") && strings.Contains(path, "/orders/"):
		out := map[string]any{"order": nil}
		if n := len(f.orders); n > 0 {
			out["order"] = f.orders[n-1]
		}
		reply(out)
	case strings.HasSuffix(path, "/recent") && strings.Contains(path, "/orders/"):
		recent := slices.Clone(f.orders)
		slices.Reverse(recent)
		reply(map[string]any{"orders": recent})
	case strings.Contains(path, "/orders/"):
		for _, o := range f.orders {
			if strings.HasSuffix(path, o.ID.String()) {
				reply(o)
			}
		}
	case strings.HasSuffix(path, "/open") && strings.Contains(path, "/estimates/") && f.meal != nil:
		reply(map[string]any{"found": true, "estimate": f.meal})
	case strings.HasSuffix(path, "/profiles/ensure"):
		reply(map[string]any{"profile": models.ChatProfile{ChatID: testChat, Timezone: "Asia/Qyzylorda", DefaultTone: "neutral"}})
	case strings.Contains(path, "/profiles/"):
		reply(models.ChatProfile{ChatID: testChat, Timezone: "Asia/Qyzylorda", DefaultTone: "neutral"})
	case strings.HasSuffix(path, "/steps"):
		var step models.AgentStep
		read(&step)
		f.steps = append(f.steps, step)
		reply(step)
	case strings.HasSuffix(path, "/finish"):
		var end models.RunFinish
		read(&end)
		f.ends = append(f.ends, end)
		reply(models.AgentRun{})
	case strings.HasSuffix(path, "/runs"):
		var run models.AgentRun
		read(&run)
		run.ID = uuid.New()
		f.runs = append(f.runs, run)
		reply(run)
	case strings.Contains(path, "/messages/") && r.Method == http.MethodGet:
		reply(map[string]any{"messages": f.history})
	case strings.Contains(path, "/messages/") && r.Method == http.MethodPost:
		var out models.OutgoingMessage
		read(&out)
		if f.deaf {
			http.Error(w, "{}", http.StatusServiceUnavailable)
			return
		}
		f.sent = append(f.sent, out)
		reply(models.DialogMessage{ID: uuid.New()})
	case strings.Contains(path, "/messages/") && r.Method == http.MethodPatch:
		var in struct {
			Text string `json:"text"`
		}
		read(&in)
		f.edits[path[strings.LastIndex(path, "/")+1:]] = in.Text
		reply(models.DialogMessage{ID: f.history[0].ID})
	case strings.Contains(path, "/forms/"):
		var in models.FormOpening
		read(&in)
		f.forms = append(f.forms, in)
		card := models.FormCard{ID: uuid.New(), Kind: in.Kind, Text: "1. Бицепс — 6 подходов"}
		if in.Choice != nil {
			card.Text = in.Choice.Question + "\n" + strings.Join(in.Choice.Options, "\n")
		}
		reply(card)
	case strings.Contains(path, "/journal/"):
		reply(f.journal)
	case strings.Contains(path, "/day/"):
		reply(f.day)
	case strings.Contains(path, "/dialog/") && r.Method == http.MethodPost:
		var in models.DialogAppend
		read(&in)
		f.appended = append(f.appended, in)
		reply(map[string]any{})
	default:
		reply(map[string]any{})
	}
}

func (f *fakeCore) saveOrder(in models.Order) models.Order {
	if in.ID == uuid.Nil {
		in.ID, in.CreatedAt = uuid.New(), time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC)
	}
	for i, o := range f.orders {
		if o.ID == in.ID {
			f.orders[i] = in
			return in
		}
	}
	f.orders = append(f.orders, in)
	return in
}

type sink struct {
	mu   sync.Mutex
	sent map[string][][]byte
}

func (s *sink) Send(topic, _ string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent[topic] = append(s.sent[topic], value)
	return nil
}

func (s *sink) response(t *testing.T) contracts.AgentResponse {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sent[kafkax.TopicAgentResponses]) != 1 {
		t.Fatalf("%d responses", len(s.sent[kafkax.TopicAgentResponses]))
	}
	var resp contracts.AgentResponse
	if err := json.Unmarshal(s.sent[kafkax.TopicAgentResponses][0], &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func stand(t *testing.T, core *fakeCore, answers ...openrouter.Message) (*Service, *script, *sink) {
	t.Helper()
	core.edits = map[string]string{}
	srv := httptest.NewServer(core)
	t.Cleanup(srv.Close)
	library, err := skills.Load(bot.SkillsFS)
	if err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+5", 5*3600)
	core.journal.From = time.Date(2026, 12, 14, 2, 41, 0, 0, zone)
	core.journal.To = time.Date(2026, 12, 14, 11, 0, 0, 0, zone)
	llm, bus := &script{answers: answers}, &sink{sent: map[string][][]byte{}}
	return &Service{
		Cfg: config.Config{LLMModel: "m", LLMTimeoutSec: 5}, Log: zap.NewNop(), Core: coreclient.New(srv.URL), Prod: bus,
		Engine: &react.Engine{LLM: llm, Model: "m"}, LLM: llm, Prompts: prompts.New("", bot.PromptsFS, Fallbacks), Skills: library,
		Now: func() time.Time { return time.Date(2026, 12, 14, 6, 0, 0, 0, time.UTC) },
	}, llm, bus
}

func settle(t *testing.T, svc *Service) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := svc.Flush(ctx); err != nil {
		t.Fatal(err)
	}
}

func message(role, origin, text string, at time.Time) models.DialogMessage {
	return models.DialogMessage{ID: uuid.MustParse("1a2b3c4d-0000-4000-8000-000000000000"), Role: role, Origin: origin, Content: &text, CreatedAt: at}
}

func (s *sink) reactions(t *testing.T) []string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, raw := range s.sent[kafkax.TopicTgOutgoing] {
		var m contracts.TgOutgoing
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if m.ReactTo != 0 {
			out = append(out, m.Reaction)
		}
		if m.Text != "" {
			t.Errorf("a text went past the core: %q", m.Text)
		}
	}
	return out
}

func tell(t *testing.T, svc *Service, text string) {
	t.Helper()
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: text})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicTgUpdates, nil, raw); err != nil {
		t.Fatal(err)
	}
}

func TestTheDialogSeesTimesAndSendsOnlyTheAnswerThatPassed(t *testing.T) {
	const asked, right = "Во сколько был зал и когда пошла работа?", "Зал был 09:45–10:21, работа пошла в 10:45."
	at := time.Date(2026, 12, 14, 5, 45, 0, 0, time.UTC)
	core := &fakeCore{
		history: []models.DialogMessage{
			message(models.RoleAssistant, models.OriginBackground, "Работа стоит уже 60 минут", at.Add(-20*time.Minute)),
			message(models.RoleUser, models.OriginDialog, asked, at),
		},
		journal: models.Journal{Entries: []models.JournalEntry{{}}, Text: "- 09:45–10:21 (36 мин) Тренировка [по браслету]\n"},
	}
	svc, llm, bus := stand(t, core,
		openrouter.Message{Content: "Во сколько был зал?", Model: "vendor/small", Attempts: 2, Usage: openrouter.Usage{PromptTokens: 900, ReasoningTokens: 40, CostUSD: 0.001}},
		openrouter.Message{Content: "[14.12 11:00 #ffffffff] " + right},
	)
	llm.judge = func(matter string) string {
		if strings.HasSuffix(strings.TrimSpace(matter), "Во сколько был зал?") {
			return undone("Вопрос Павлу вместо ответа: время зала есть в журнале.")
		}
		return approved
	}
	tell(t, svc, asked)
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != right || core.sent[0].RunID == nil || !core.sent[0].Permit.Covers(right) {
		t.Fatalf("sent %+v", core.sent)
	}
	if len(llm.asked) != 2 || strings.Join(llm.checks, " ") != "judge judge" {
		t.Fatalf("the model was asked %d times, checks %v", len(llm.asked), llm.checks)
	}
	first := llm.asked[0].Messages
	if state := first[len(first)-2]; state.Role != "system" || !strings.Contains(state.Content, "09:45–10:21 (36 мин) Тренировка") {
		t.Errorf("the state of the day is not right before his words: %+v", state)
	}
	if strings.Contains(first[0].Content, "09:45") {
		t.Error("the changing part got into the constant instruction")
	}
	if got := first[len(first)-1].Content; got != "[14.12 10:45 #1a2b3c4d] "+asked {
		t.Errorf("the last message is %q", got)
	}
	if got := first[len(first)-3].Content; !strings.Contains(got, "бот написал сам] Работа стоит уже 60 минут") {
		t.Errorf("the background message is %q", got)
	}
	note := llm.asked[1].Messages[len(llm.asked[1].Messages)-1].Content
	if !strings.Contains(note, "Черновик не отправлен") || !strings.Contains(note, "время зала есть в журнале") {
		t.Errorf("the gate says %q", note)
	}
	if len(core.ends) != 1 || core.ends[0].Status != models.RunDone || core.runs[0].Thread != models.ThreadDialog || core.runs[0].Title != asked {
		t.Errorf("run %+v %+v", core.runs, core.ends)
	}
	if len(core.orders) != 1 || core.orders[0].Status != models.OrderAnswered || core.orders[0].NextAt != nil || len(core.orders[0].Needs) != 0 {
		t.Errorf("order %+v", core.orders)
	}
	if len(bus.reactions(t)) != 0 {
		t.Error("an answered message needs no reaction")
	}
	var written models.AgentStep
	var verdicts []string
	for _, step := range core.steps {
		if step.Kind == models.StepModel && step.Title == "Пишу ответ" && written.ID == uuid.Nil {
			written = step
		}
		if step.Kind == models.StepCheck {
			verdicts = append(verdicts, step.Title+": "+step.Summary)
		}
	}
	if written.Model != "vendor/small" || written.Attempts != 2 || written.ReasoningTokens != 40 || written.PromptTokens != 900 || !strings.Contains(written.Input, "Системная инструкция:") || !strings.Contains(written.Input, asked) {
		t.Errorf("the first model step: %+v", written)
	}
	if strings.Join(verdicts, "; ") != "Проверка перед отправкой: ответ не пропущен; Проверка перед отправкой: ответ пропущен" {
		t.Errorf("checks %q", verdicts)
	}
}

func TestABackgroundMessageSaysOnlyWhatTheDataSays(t *testing.T) {
	request := contracts.AgentRequest{CorrelationID: "c1", Kind: models.KindQuestion, Context: map[string]any{
		"chat_id": testChat, "reason": "stall_nudge", "stall_minutes": 150, "pending_titles": []string{"Диплом"},
	}}
	for name, tc := range map[string]struct {
		answers  []openrouter.Message
		text     string
		withheld string
		status   string
	}{
		"true":                   {[]openrouter.Message{{Content: "2 ч 30 мин без помидоров. Начни с диплома."}}, "2 ч 30 мин без помидоров. Начни с диплома.", "", models.RunDone},
		"rewritten":              {[]openrouter.Message{{Content: "Работа идёт 28 минут."}, {Content: "150 мин без помидоров."}}, "150 мин без помидоров.", "", models.RunDone},
		"wrong twice":            {[]openrouter.Message{{Content: "Работа идёт 28 минут."}, {Content: "Прошло 45 минут."}}, "Уже 2 ч 30 мин без помидоров. В планах: «Диплом». Начни с одного помидора.", "", models.RunDone},
		"not the time":           {[]openrouter.Message{{Content: "НЕ ПИСАТЬ: он в зале"}}, "", "он в зале", models.RunSkipped},
		"the model is away":      {nil, "Уже 2 ч 30 мин без помидоров. В планах: «Диплом». Начни с одного помидора.", "", models.RunDone},
		"refused without reason": {[]openrouter.Message{{Content: "Не писать"}}, "", "незачем", models.RunSkipped},
	} {
		core := &fakeCore{}
		svc, _, bus := stand(t, core, tc.answers...)
		raw, _ := json.Marshal(request)
		if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
			t.Fatal(err)
		}
		settle(t, svc)
		resp := bus.response(t)
		if resp.Text != tc.text || resp.Withheld != tc.withheld || resp.RunID == "" {
			t.Errorf("%s: %+v", name, resp)
		}
		if len(core.ends) != 1 || core.ends[0].Status != tc.status || core.runs[0].Thread != models.ThreadWatch || core.runs[0].ChatID != testChat {
			t.Errorf("%s: run %+v %+v", name, core.runs, core.ends)
		}
	}
}

func TestTheBotCorrectsItsOwnMessage(t *testing.T) {
	at := time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)
	core := &fakeCore{
		history: []models.DialogMessage{message(models.RoleAssistant, models.OriginBackground, "Зал был 07:10–08:20.", at)},
		journal: models.Journal{Entries: []models.JournalEntry{{}}, Text: "- 09:45–10:21 (36 мин) Тренировка\n"},
	}
	svc, _, bus := stand(t, core,
		toolCall("edit_message", `{"message":"#1a2b3c4d","text":"Зал был 09:00–10:00."}`),
		toolCall("edit_message", `{"message":"#1a2b3c4d","text":"Зал был 09:45–10:21."}`),
		openrouter.Message{Content: "Исправил время зала."},
	)
	raw, _ := json.Marshal(contracts.AgentRequest{CorrelationID: "review-1", Kind: models.KindSelfReview, Context: map[string]any{"chat_id": testChat}})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
	if len(core.edits) != 1 || core.edits["#1a2b3c4d"] != "Зал был 09:45–10:21." {
		t.Errorf("edits %v", core.edits)
	}
	if len(bus.sent[kafkax.TopicAgentResponses]) != 0 || len(core.sent) != 0 {
		t.Error("a review must not send anything")
	}
	if len(core.ends) != 1 || core.ends[0].Status != models.RunDone || core.ends[0].Result != "Исправил время зала." {
		t.Errorf("end %+v", core.ends)
	}
}

func TestTheFallbackAfterAFailedModelIsLoggedInRussian(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core)
	raw, _ := json.Marshal(contracts.AgentRequest{CorrelationID: "c1", Kind: models.KindQuestion, Context: map[string]any{
		"chat_id": testChat, "reason": "stall_nudge", "stall_minutes": 150, "pending_titles": []string{"Диплом"},
	}})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
	if len(core.runs) != 1 || core.runs[0].Title != "Работа стоит" || core.runs[0].Kind != models.KindQuestion {
		t.Fatalf("run %+v", core.runs)
	}
	var model, fallback models.AgentStep
	for _, step := range core.steps {
		switch step.Kind {
		case models.StepModel:
			model = step
		case models.StepLog:
			fallback = step
		}
	}
	if model.Title != "Пишу сообщение" || model.Error != "Модель не ответила вовремя" || model.RawError != "context deadline exceeded" {
		t.Errorf("the model step: %+v", model)
	}
	if fallback.Title != "Модель не ответила, ушёл запасной текст" || fallback.Error != model.Error || fallback.RawError != model.RawError {
		t.Errorf("the fallback step: %+v", fallback)
	}
}

func TestAnActionOfTheAgentIsNotedInTheBodyThread(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core)
	args := `{"weight": 80}`
	svc.recordWrite(testChat, react.Step{Kind: react.StepTool, Name: "set_profile", Input: args, Output: "сохранено"})
	svc.recordWrite(testChat, react.Step{Kind: react.StepTool, Name: "get_profile", Input: "{}", Output: "{}"})
	settle(t, svc)
	if len(core.runs) != 1 || core.runs[0].Thread != models.ThreadBody || core.runs[0].Title != worklog.Done("set_profile", args) || core.runs[0].Title == "" {
		t.Fatalf("runs %+v", core.runs)
	}
	if len(core.steps) != 1 || core.steps[0].Kind != models.StepTool || core.steps[0].ID == uuid.Nil || len(core.ends) != 1 || core.ends[0].Status != models.RunDone {
		t.Errorf("steps %+v ends %+v", core.steps, core.ends)
	}
}
