package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func (s *recordingSender) outgoing(t *testing.T) []contracts.TgOutgoing {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.TgOutgoing
	for i, topic := range s.topics {
		if topic != kafkax.TopicTgOutgoing {
			continue
		}
		var m contracts.TgOutgoing
		if err := json.Unmarshal(s.values[i], &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func TestTheBotEditsAndDeletesItsOwnMessages(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	sent, err := a.SendMessage(ctx, testChatID, contracts.ChannelTelegram, models.OutgoingMessage{Text: "Зал был 07:10–08:20."})
	if err != nil {
		t.Fatal(err)
	}
	ack, _ := json.Marshal(contracts.TgSent{CorrelationID: correlationMessage + sent.ID.String(), ChatID: testChatID, MessageID: 900, DialogID: sent.ID.String()})
	if err := a.HandleTgSent(ctx, ack); err != nil {
		t.Fatal(err)
	}
	if _, err := a.EditMessage(ctx, testChatID, "#"+sent.Ref(), "Зал был 09:45–10:21."); err != nil {
		t.Fatal(err)
	}
	said := "Я был в зале"
	mine, err := a.AppendDialogMessage(ctx, testChatID, models.DialogAppend{Role: models.RoleUser, Content: &said})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.EditMessage(ctx, testChatID, mine.Ref(), "нет"); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("Pavel's message was edited: %v", err)
	}
	found, err := a.SearchDialog(ctx, testChatID, models.DialogQuery{Text: "09:45"})
	if err != nil || len(found) == 0 || found[0].Text() != "Зал был 09:45–10:21." || found[0].OriginalContent == nil || found[0].EditedAt == nil {
		t.Fatalf("found %+v, %v", found, err)
	}
	if _, err := a.DeleteMessage(ctx, testChatID, sent.Ref()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.EditMessage(ctx, testChatID, sent.Ref(), "ещё раз"); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("a deleted message was edited: %v", err)
	}
	out := sender.outgoing(t)
	if len(out) != 3 || out[0].Text != "Зал был 07:10–08:20." || out[1].EditMessageID != 900 || out[1].Text != "Зал был 09:45–10:21." || out[2].DeleteMessageID != 900 {
		t.Errorf("telegram got %+v", out)
	}
}

func TestARunKeepsItsStepsTokensAndCost(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	run, err := a.StartRun(ctx, models.AgentRun{ChatID: testChatID, Thread: models.ThreadWatch, Kind: "question", Title: "Работа стоит"})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []models.AgentStep{
		{Kind: models.StepModel, Name: "m", Tokens: models.Tokens{PromptTokens: 1000, CompletionTokens: 50, CostUSD: 0.002}},
		{Kind: models.StepTool, Name: "get_journal", Output: strings.Repeat("ж", stepTextLimit+10)},
		{Kind: models.StepModel, Name: "m", Tokens: models.Tokens{PromptTokens: 1200, CompletionTokens: 10, CachedTokens: 900, CostUSD: 0.001}},
	} {
		if _, err := a.AddStep(ctx, run.ID, step); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.FinishRun(ctx, run.ID, models.RunFinish{Status: models.RunSkipped, Result: "Не написал: он в зале"}); err != nil {
		t.Fatal(err)
	}
	runs, err := a.Runs(ctx, models.RunQuery{ChatID: testChatID, Thread: models.ThreadWatch})
	if err != nil || len(runs) != 1 {
		t.Fatalf("%v %v", runs, err)
	}
	got := runs[0]
	if got.PromptTokens != 2200 || got.CompletionTokens != 60 || got.CachedTokens != 900 || got.CostUSD < 0.00299 || got.ModelCalls != 2 || got.ToolCalls != 1 || got.FinishedAt == nil {
		t.Errorf("run %+v", got)
	}
	if len(got.Steps) != 3 || got.Steps[1].Seq != 2 || len([]rune(got.Steps[1].Output)) != stepTextLimit+1 {
		t.Errorf("steps %d", len(got.Steps))
	}
	if _, err := a.StartRun(ctx, models.AgentRun{ChatID: testChatID, Thread: "nowhere", Kind: "x", Title: "x"}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("an unknown thread was accepted: %v", err)
	}
	usage, err := a.Usage(ctx, testChatID)
	if err != nil || usage.Today.ModelCalls != 2 || len(usage.Models) != 1 || usage.Models[0].Model != "m" {
		t.Errorf("usage %+v, %v", usage, err)
	}
	threads, err := a.ThreadList(ctx, testChatID)
	if err != nil || len(threads) != len(models.Threads) {
		t.Fatalf("threads %v, %v", threads, err)
	}
	for _, thread := range threads {
		if thread.Writable != (thread.ID == models.ThreadDialog) || (thread.Runs == 1) != (thread.ID == models.ThreadWatch) {
			t.Errorf("thread %+v", thread)
		}
	}
}

func TestTheBotReviewsItsMessagesOnlyWhenThereIsSomethingNew(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.SelfReviewMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	p, _, err := a.EnsureProfile(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	asked := func() int {
		sender.mu.Lock()
		defer sender.mu.Unlock()
		n := 0
		for _, topic := range sender.topics {
			if topic == kafkax.TopicAgentRequests {
				n++
			}
		}
		return n
	}
	now := time.Now().UTC()
	a.requestSelfReview(ctx, p, now)
	if asked() != 0 {
		t.Fatal("there is nothing to review yet")
	}
	if _, err := a.SendMessage(ctx, testChatID, "", models.OutgoingMessage{Text: "Зал был 07:10–08:20."}); err != nil {
		t.Fatal(err)
	}
	now = time.Now().UTC().Add(time.Second)
	for i, tc := range []struct {
		after time.Duration
		fact  string
		want  int
	}{{0, "", 1}, {time.Minute, "", 1}, {61 * time.Minute, "", 1}, {62 * time.Minute, logic.PhoneWorkout, 2}} {
		if tc.fact != "" {
			ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "d", Source: "phone", Kind: tc.fact, Detail: []byte("{}"), OccurredAt: now, CreatedAt: now.Add(tc.after)}
			if err := a.DB.Create(&ev).Error; err != nil {
				t.Fatal(err)
			}
		}
		a.requestSelfReview(ctx, p, now.Add(tc.after))
		if got := asked(); got != tc.want {
			t.Errorf("%d: asked %d times, want %d", i, got, tc.want)
		}
		if i == 0 {
			done := models.AgentRun{ChatID: testChatID, Kind: models.KindSelfReview, Thread: models.ThreadWatch, Status: models.RunDone, StartedAt: now}
			if err := a.DB.Create(&done).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTheJournalTellsWhenEverythingHappened(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, err := a.IngestPhoneUsage(ctx, activityBatch("b1")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	healthBatch(t, a, "h1", `{"id":"s1","kind":"sleep","at":"2026-12-07T21:10:00Z","detail":{"start":"2026-12-07T21:10:00Z","end":"2026-12-08T02:30:00Z"}}`)
	journal, err := a.Journal(ctx, testChatID, models.JournalQuery{Date: "2026-12-08"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-12-08, вторник", "10:00", "YouTube"} {
		if !strings.Contains(journal.Text, want) {
			t.Errorf("the journal has no %q:\n%s", want, journal.Text)
		}
	}
	for _, e := range journal.Entries {
		if e.At.IsZero() || e.Title == "" {
			t.Errorf("an entry without a time or a title: %+v", e)
		}
	}
	if _, err := a.Journal(ctx, testChatID, models.JournalQuery{Date: "2030-01-01"}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("a day that has not come: %v", err)
	}
}
