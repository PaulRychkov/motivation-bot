package run

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const testChat = 77

type script struct {
	mu      sync.Mutex
	answers []openrouter.Message
	asked   []openrouter.ChatRequest
}

func (s *script) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, in)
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
	mu      sync.Mutex
	history []models.DialogMessage
	journal models.Journal
	runs    []models.AgentRun
	steps   []models.AgentStep
	ends    []models.RunFinish
	sent    []models.OutgoingMessage
	edits   map[string]string
	forms   []models.FormOpening
}

func (f *fakeCore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	read := func(v any) { _ = json.NewDecoder(r.Body).Decode(v) }
	path := r.URL.Path
	switch {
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
	default:
		reply(map[string]any{})
	}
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

func message(role, origin, text string, at time.Time) models.DialogMessage {
	return models.DialogMessage{ID: uuid.MustParse("1a2b3c4d-0000-4000-8000-000000000000"), Role: role, Origin: origin, Content: &text, CreatedAt: at}
}

func TestTheDialogSeesTimesAndChecksTheAnswerOnce(t *testing.T) {
	at := time.Date(2026, 12, 14, 5, 45, 0, 0, time.UTC)
	core := &fakeCore{
		history: []models.DialogMessage{
			message(models.RoleAssistant, models.OriginBackground, "Работа стоит уже 60 минут", at.Add(-20*time.Minute)),
			message(models.RoleUser, models.OriginDialog, "Сейчас работа стартанула", at),
		},
		journal: models.Journal{Entries: []models.JournalEntry{{}}, Text: "- 09:45–10:21 (36 мин) Тренировка [по браслету]\n"},
	}
	svc, llm, _ := stand(t, core,
		openrouter.Message{Content: "Во сколько был зал?", Usage: openrouter.Usage{PromptTokens: 900, CostUSD: 0.001}},
		openrouter.Message{Content: "[14.12 11:00 #ffffffff] Зал был 09:45–10:21, работа пошла в 10:45."},
	)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: "Сейчас работа стартанула"})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicTgUpdates, nil, raw); err != nil {
		t.Fatal(err)
	}
	if len(core.sent) != 1 || core.sent[0].Text != "Зал был 09:45–10:21, работа пошла в 10:45." || core.sent[0].RunID == nil {
		t.Fatalf("sent %+v", core.sent)
	}
	if len(llm.asked) != 2 {
		t.Fatalf("the model was asked %d times", len(llm.asked))
	}
	first := llm.asked[0].Messages
	if !strings.Contains(first[0].Content, "09:45–10:21 (36 мин) Тренировка") {
		t.Error("the journal is not in the prompt")
	}
	if got := first[len(first)-1].Content; got != "[14.12 10:45 #1a2b3c4d] Сейчас работа стартанула" {
		t.Errorf("the last message is %q", got)
	}
	if got := first[len(first)-2].Content; !strings.Contains(got, "бот написал сам] Работа стоит уже 60 минут") {
		t.Errorf("the background message is %q", got)
	}
	note := llm.asked[1].Messages[len(llm.asked[1].Messages)-1].Content
	if !strings.Contains(note, "«Сейчас работа стартанула»") || !strings.Contains(note, "есть вопрос") {
		t.Errorf("the check says %q", note)
	}
	kinds := map[string]int{}
	for _, step := range core.steps {
		kinds[step.Kind]++
	}
	if kinds[models.StepModel] != 2 || kinds[models.StepCheck] != 1 || kinds[models.StepSkill] == 0 {
		t.Errorf("steps %v", kinds)
	}
	if len(core.ends) != 1 || core.ends[0].Status != models.RunDone || core.runs[0].Thread != models.ThreadDialog {
		t.Errorf("run %+v %+v", core.runs, core.ends)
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
		history: []models.DialogMessage{message(models.RoleAssistant, models.OriginDialog, "Зал был 07:10–08:20.", at)},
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
