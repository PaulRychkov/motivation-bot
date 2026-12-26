package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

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
	sent, err := a.SendMessage(ctx, testChatID, contracts.ChannelTelegram, models.OutgoingMessage{Text: "Зал был 07:10–08:20.", Origin: models.OriginBackground})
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
		{Kind: models.StepModel, Name: "m", Tokens: models.Tokens{PromptTokens: 1200, CompletionTokens: 10, CachedTokens: 900, ReasoningTokens: 30, CostUSD: 0.001}},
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
	if got.PromptTokens != 2200 || got.CompletionTokens != 60 || got.CachedTokens != 900 || got.ReasoningTokens != 30 || got.CostUSD < 0.00299 || got.ModelCalls != 2 || got.ToolCalls != 1 || got.FinishedAt == nil {
		t.Errorf("run %+v", got)
	}
	if len(got.Steps) != 3 || got.Steps[1].Seq != 2 || got.Steps[1].Output != "" || !got.Steps[1].Details || got.Steps[0].Details {
		t.Errorf("the list keeps its steps light: %+v", got.Steps)
	}
	full, err := a.Run(ctx, testChatID, run.ID)
	if err != nil || len(full.Steps) != 3 || len([]rune(full.Steps[1].Output)) != stepTextLimit+1 || !full.Steps[1].Truncated || !full.Steps[1].Details {
		t.Errorf("the whole run: %+v, %v", full.Steps, err)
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
		if watch := thread.ID == models.ThreadWatch; (thread.LastAt != nil) != watch || (thread.LastTitle == "Работа стоит") != watch || (thread.LastStatus == models.RunSkipped) != watch || thread.Running {
			t.Errorf("the last run of a thread: %+v", thread)
		}
	}
}

func chatEvents(t *testing.T, s *recordingSender) []models.ChatEvent {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []models.ChatEvent
	for i, topic := range s.topics {
		if topic != kafkax.TopicChatEvents {
			continue
		}
		var ev models.ChatEvent
		if err := json.Unmarshal(s.values[i], &ev); err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

func TestOneRunIsOpenedWholeAndItsStepsAreNotWrittenTwice(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	id := uuid.New()
	run := models.AgentRun{ID: id, ChatID: testChatID, Thread: models.ThreadWatch, Kind: "question", Title: "Работа стоит"}
	for range 2 {
		if started, err := a.StartRun(ctx, run); err != nil || started.ID != id {
			t.Fatalf("%+v, %v", started, err)
		}
	}
	step := models.AgentStep{
		ID: uuid.New(), Kind: models.StepTool, Name: "get_journal", Title: "Смотрю журнал: сегодня", Summary: "3 события",
		Input: `{"date":"2026-12-14"}`, Output: "- 09:45 зал", Error: "Сервис не ответил вовремя", RawError: "context deadline exceeded",
		Request:  models.PackFields([]models.Field{{Label: "День", Value: "14 декабря"}}),
		Response: models.PackFields([]models.Field{{Label: "События", Value: "3"}}),
	}
	for range 2 {
		light, err := a.AddStep(ctx, id, step)
		if err != nil || light.Seq != 1 || light.Input != "" || light.Output != "" || light.Request != nil || !light.Details || light.Title != step.Title {
			t.Fatalf("the step in the answer: %+v, %v", light, err)
		}
	}
	if _, err := a.FinishRun(ctx, id, models.RunFinish{Status: models.RunDone, Result: "Написал"}); err != nil {
		t.Fatal(err)
	}
	runs, err := a.Runs(ctx, models.RunQuery{ChatID: testChatID, Thread: models.ThreadWatch})
	if err != nil || len(runs) != 1 || len(runs[0].Steps) != 1 {
		t.Fatalf("%+v, %v", runs, err)
	}
	if listed := runs[0].Steps[0]; listed.Input != "" || listed.RawError != "" || listed.Response != nil || listed.Summary != "3 события" || listed.Error != step.Error {
		t.Errorf("a step of the list: %+v", listed)
	}
	full, err := a.Run(ctx, testChatID, id)
	if err != nil || len(full.Steps) != 1 {
		t.Fatalf("%+v, %v", full, err)
	}
	whole := full.Steps[0]
	if whole.Input != step.Input || whole.Output != step.Output || whole.RawError != "context deadline exceeded" || models.UnpackFields(whole.Request)[0].Label != "День" || models.UnpackFields(whole.Response)[0].Value != "3" {
		t.Errorf("a step of the run: %+v", whole)
	}
	if _, err := a.Run(ctx, testChatID+1, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("a run of another chat: %v", err)
	}
	var kinds []string
	for _, ev := range chatEvents(t, sender) {
		kinds = append(kinds, ev.Type)
		if ev.Type == models.ChatEventStep && (ev.Step.Input != "" || ev.Step.Title != step.Title || ev.Run.Steps != nil) {
			t.Errorf("a step event is light: %+v", ev.Step)
		}
	}
	if strings.Join(kinds, " ") != "run step run" {
		t.Errorf("events %v", kinds)
	}
}

func TestAnAbandonedRunIsClosedAndTheChatIsTold(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	stuck, err := a.StartRun(ctx, models.AgentRun{ChatID: testChatID, Thread: models.ThreadWatch, Kind: "question", Title: "Зависший", StartedAt: time.Now().UTC().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	alive, err := a.StartRun(ctx, models.AgentRun{ChatID: testChatID, Thread: models.ThreadWatch, Kind: "question", Title: "Живой"})
	if err != nil {
		t.Fatal(err)
	}
	a.closeAbandonedRuns(ctx)
	closed, err := a.Run(ctx, testChatID, stuck.ID)
	if err != nil || closed.Status != models.RunFailed || closed.Result != "прервано перезапуском" || closed.FinishedAt == nil {
		t.Errorf("the stuck run: %+v, %v", closed, err)
	}
	if still, _ := a.Run(ctx, testChatID, alive.ID); still.Status != models.RunRunning {
		t.Errorf("a live run was closed: %+v", still)
	}
	events := chatEvents(t, sender)
	if last := events[len(events)-1]; last.Type != models.ChatEventRun || last.Run.ID != stuck.ID || last.Run.Status != models.RunFailed {
		t.Errorf("the chat was not told: %+v", last)
	}
	threads, err := a.ThreadList(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	for _, thread := range threads {
		if thread.ID == models.ThreadWatch && (!thread.Running || thread.LastTitle != "Зависший" || thread.LastStatus != models.RunFailed || thread.LastAt == nil) {
			t.Errorf("the watch thread: %+v", thread)
		}
	}
}

func TestARepeatedDecisionIsCountedNotWrittenAgainEvenAfterARestart(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	const idle = "Не писал о работе: идёт помидор"
	for range 3 {
		a.skipped(ctx, testChatID, nil, models.ThreadWatch, kindWorkNudge, idle)
	}
	restarted := New(a.DB, sender, a.Cfg, zap.NewNop())
	restarted.skipped(ctx, testChatID, nil, models.ThreadWatch, kindWorkNudge, idle)
	restarted.skipped(ctx, testChatID, nil, models.ThreadWatch, kindWorkNudge, "Не писал о работе: ноутбук занят")
	restarted.skipped(ctx, testChatID, nil, models.ThreadWatch, kindWorkNudge, idle)
	restarted.broke(ctx, testChatID, nil, models.ThreadWatch, kindWorkNudge, idle, "телефон не ответил")
	runs, err := restarted.Runs(ctx, models.RunQuery{ChatID: testChatID, Thread: models.ThreadWatch})
	if err != nil || len(runs) != 3 {
		t.Fatalf("%d runs, %v", len(runs), err)
	}
	byTitle := map[string]models.AgentRun{}
	for _, run := range runs {
		byTitle[run.Title+"|"+run.Status] = run
	}
	first := byTitle[idle+"|"+models.RunSkipped]
	if first.Repeats != 5 || first.FinishedAt == nil || first.LastAt.Before(first.StartedAt) || len(first.Steps) != 0 {
		t.Errorf("the first decision: %+v", first)
	}
	if other := byTitle["Не писал о работе: ноутбук занят|"+models.RunSkipped]; other.Repeats != 1 {
		t.Errorf("a changed reason starts a new row: %+v", other)
	}
	if failed := byTitle[idle+"|"+models.RunFailed]; failed.Repeats != 1 || failed.Result != "телефон не ответил" {
		t.Errorf("a failure is its own row: %+v", failed)
	}
	var told models.AgentRun
	for _, ev := range chatEvents(t, sender) {
		if ev.Run != nil && ev.Run.ID == first.ID {
			told = *ev.Run
		}
	}
	if told.Repeats != 5 {
		t.Errorf("the chat saw %d repeats, want 5", told.Repeats)
	}
}

func TestATallyOfTheDayAddsUpInOneRow(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	for _, batch := range []struct{ stored, duplicates int }{{12, 3}, {5, 0}} {
		a.decide(ctx, decision{
			ChatID: testChatID, Thread: models.ThreadData, Kind: kindPhoneEvents, Title: "Телефон прислал события", Status: models.RunDone,
			Tally: []tally{{Label: "принято", Count: batch.stored}, {Label: "повторов", Count: batch.duplicates}},
		})
	}
	runs, err := a.Runs(ctx, models.RunQuery{ChatID: testChatID, Thread: models.ThreadData})
	if err != nil || len(runs) != 1 {
		t.Fatalf("%d runs, %v", len(runs), err)
	}
	if runs[0].Repeats != 2 || runs[0].Result != "Принято 17, повторов 3" || len(runs[0].Data) != 0 {
		t.Errorf("the row: %+v", runs[0])
	}
	full, err := a.Run(ctx, testChatID, runs[0].ID)
	if err != nil || len(full.Steps) != 1 || full.Steps[0].Title != "Итого за день" {
		t.Fatalf("%+v, %v", full.Steps, err)
	}
	totals := models.UnpackFields(full.Steps[0].Request)
	if len(totals) != 2 || totals[0].Label != "принято" || totals[0].Value != "17" || totals[1].Value != "3" {
		t.Errorf("totals %+v", totals)
	}
}

func TestADecisionNeedsAChatAndAZeroTallyIsNotShown(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if id := a.skipped(ctx, 0, nil, models.ThreadWatch, kindWorkNudge, "Не писал"); id != uuid.Nil {
		t.Errorf("a decision without a chat: %v", id)
	}
	a.decide(ctx, decision{ChatID: testChatID, Thread: models.ThreadData, Kind: kindEvents, Title: "Пришли события от помидора", Status: models.RunDone, Tally: []tally{{Label: "принято", Count: 0}, {Label: "повторов", Count: 1}}})
	runs, _ := a.Runs(ctx, models.RunQuery{ChatID: testChatID, Thread: models.ThreadData})
	if len(runs) != 1 || runs[0].Result != "Повторов 1" {
		t.Errorf("runs %+v", runs)
	}
}

func pictureOf(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAFileIsKeptWholeWithoutAThumbnail(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	body := []byte("PK\x03\x04 an android package")
	saved, err := a.SaveAttachment(ctx, models.Attachment{ChatID: testChatID, Mime: "application/vnd.android.package-archive", Body: body})
	if err != nil || len(saved.Thumb) != 0 {
		t.Fatalf("the file was not kept as it is: %v", err)
	}
	kept, err := a.Attachment(ctx, saved.ID)
	if err != nil || kept.Mime != "application/vnd.android.package-archive" || !bytes.Equal(kept.Body, body) {
		t.Errorf("kept %q %v", kept.Mime, err)
	}
	if _, err := a.SaveAttachment(ctx, models.Attachment{ChatID: testChatID, Body: body}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("a file without a type was taken: %v", err)
	}
}

func TestAPictureGetsItsThumbnailOnceAndAnOldOneGetsItWhenAsked(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	body := pictureOf(t, 1200, 600)
	saved, err := a.SaveAttachment(ctx, models.Attachment{ChatID: testChatID, Mime: "image/png", Body: body})
	if err != nil || len(saved.Thumb) == 0 {
		t.Fatalf("a new picture has no thumbnail: %v", err)
	}
	old := models.Attachment{ID: uuid.New(), ChatID: testChatID, Mime: "image/png", Body: body}
	if err := a.DB.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]uuid.UUID{"new": saved.ID, "old": old.ID} {
		thumb, err := a.AttachmentThumb(ctx, id)
		if err != nil || thumb.Mime != "image/jpeg" {
			t.Fatalf("%s: %+v, %v", name, thumb.Mime, err)
		}
		size, err := jpeg.DecodeConfig(bytes.NewReader(thumb.Body))
		if err != nil || size.Width != 320 || size.Height != 160 {
			t.Errorf("%s: %+v, %v", name, size, err)
		}
		kept, err := a.Attachment(ctx, id)
		if err != nil || len(kept.Thumb) == 0 || !bytes.Equal(kept.Body, body) {
			t.Errorf("%s: the thumbnail is kept beside the whole picture: %v", name, err)
		}
	}
	if _, err := a.AttachmentThumb(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing picture: %v", err)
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
	if _, err := a.SendMessage(ctx, testChatID, "", models.OutgoingMessage{Text: "Зал был 07:10–08:20.", Origin: models.OriginBackground}); err != nil {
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

func TestTheLastEventIsFoundWhateverItsDay(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	bed := func(days int) time.Time { return time.Now().UTC().AddDate(0, 0, -days).Truncate(time.Hour) }
	for _, days := range []int{70, 23, 1} {
		from, to := bed(days), bed(days).Add(7*time.Hour)
		slept := fmt.Sprintf(`{"t":%q,"kind":"sleep","package":"com.mi.health","label":"Mi Fitness","end":%q,"record_id":"s%d","modified_ms":1}`, from.Format(time.RFC3339), to.Format(time.RFC3339), days)
		healthBatch(t, a, fmt.Sprintf("h%d", days), slept)
	}
	for last, want := range map[int][]int{1: {1}, 2: {23, 1}, 3: {70, 23, 1}, 9: {70, 23, 1}} {
		journal, err := a.Journal(ctx, testChatID, models.JournalQuery{Kinds: []string{logic.JournalSleep}, Last: last})
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, e := range journal.Entries {
			got = append(got, int(time.Since(e.At).Hours()/24+0.5))
		}
		if !slices.Equal(got, want) {
			t.Errorf("last %d: nights %v days ago, want %v\n%s", last, got, want, journal.Text)
		}
	}
	journal, err := a.Journal(ctx, testChatID, models.JournalQuery{Kinds: []string{logic.JournalMeal}, Last: 1})
	if err != nil || len(journal.Entries) != 0 || time.Since(journal.From) < 90*24*time.Hour {
		t.Errorf("nothing was eaten, yet the journal says %+v, %v", journal, err)
	}
}

func decisionRuns(t *testing.T, a *App, thread string) map[string]models.AgentRun {
	t.Helper()
	runs, err := a.Runs(context.Background(), models.RunQuery{ChatID: testChatID, Thread: thread})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]models.AgentRun{}
	for _, run := range runs {
		out[run.Title] = run
	}
	return out
}

func TestAHeldBackMessageSaysWhyInRussian(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	now := time.Now().UTC()
	whole, day := 0, 1440
	quiet, paused := p, p
	quiet.QuietStartMin, quiet.QuietEndMin = &whole, &day
	until := models.NewDate(2099, time.December, 31)
	paused.PausedUntil = &until
	ping := createParams{Kind: models.KindFreePing, TriggeredBy: models.TriggerSchedule}
	for _, profile := range []models.ChatProfile{quiet, quiet, paused} {
		if iv, err := a.createIntervention(ctx, profile, loc, now, ping); iv != nil || err != nil {
			t.Fatalf("a message went out in silence: %+v, %v", iv, err)
		}
	}
	task := createParams{Kind: models.KindDeadlineReminder, TriggeredBy: models.TriggerSchedule, Context: map[string]any{"task_title": "Диплом"}}
	if iv, err := a.createIntervention(ctx, quiet, loc, now, task); iv != nil || err != nil {
		t.Fatalf("a reminder went out in silence: %+v, %v", iv, err)
	}
	runs := decisionRuns(t, a, models.ThreadWatch)
	if got := runs["Не отправил «Пинг»: тихие часы"]; got.Repeats != 2 || got.Status != models.RunSkipped || got.Kind != kindHeld {
		t.Errorf("quiet hours: %+v", got)
	}
	if got := runs["Не отправил «Пинг»: пауза до 31 декабря"]; got.Repeats != 1 {
		t.Errorf("a pause: %+v", runs)
	}
	if got := decisionRuns(t, a, models.ThreadPlan)["Не отправил «Напоминание: Диплом»: тихие часы"]; got.Repeats != 1 {
		t.Errorf("a reminder is told in the plan thread: %+v", got)
	}
}

func TestANudgeSaysWhyItWasNotSent(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin = 0, 1440
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if !a.nudgeBlocked(ctx, p, time.UTC, now, 600, logic.EventDay{}, kindWorkNudge, workNudgeSubject) {
		t.Fatal("the rest window did not hold the nudge")
	}
	muted := p
	until := now.Add(time.Hour)
	muted.MutedUntil = &until
	if !a.nudgeBlocked(ctx, muted, time.UTC, now, 600, logic.EventDay{}, kindStallNudge, stallNudgeSubject) {
		t.Fatal("a muted chat was nudged")
	}
	a.Cfg.PhoneRestStartMin, a.Cfg.PhoneRestEndMin = 0, 0
	if a.nudgeBlocked(ctx, p, time.UTC, now, 600, logic.EventDay{}, kindLaptopRest, laptopRestSubject) {
		t.Error("nothing holds the nudge, but it was held")
	}
	runs := decisionRuns(t, a, models.ThreadWatch)
	if len(runs) != 2 || runs["Не писал о работе: время без напоминаний"].Repeats != 1 || runs["Не писал о простое: ты просил не напоминать"].Kind != kindStallNudge {
		t.Errorf("runs %+v", runs)
	}
}

func TestTheExchangeOfDataIsCountedAndAFailureIsTold(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	event := []byte(`{"specversion":"1.0","id":"e1","source":"pomodoro","type":"pomodoro.session.completed","time":"2026-12-14T10:00:00Z","data":{}}`)
	for range 2 {
		if err := a.ingestExternalEvent(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.ingestExternalEvent(ctx, []byte(`{"specversion":"1.0","source":"pomodoro"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.IngestPhoneUsage(ctx, activityBatch("b1")); err != nil {
		t.Fatal(err)
	}
	var stored models.InboxEvent
	if err := a.DB.Where("event_id = ?", "e1").First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if err := a.deferInboxEvent(ctx, stored, errors.New("tasks 502")); err != nil {
		t.Fatal(err)
	}
	runs := decisionRuns(t, a, models.ThreadData)
	if got := runs["Пришли события от помидора"]; got.Result != "Принято 1, повторов 1" || got.Repeats != 2 || got.Status != models.RunDone {
		t.Errorf("events of the pomodoro: %+v", got)
	}
	if got := runs["Событие отброшено: нет id, источника или типа"]; got.Status != models.RunFailed {
		t.Errorf("a broken event: %+v", runs)
	}
	if got := runs["Отложил событие от помидора"]; got.Status != models.RunFailed || !strings.Contains(got.Result, "попытка 1") || !strings.Contains(got.Result, "tasks 502") {
		t.Errorf("a postponed event: %+v", got)
	}
	if got := runs["Телефон прислал события"]; !strings.HasPrefix(got.Result, "Принято ") || got.Status != models.RunDone {
		t.Errorf("events of the phone: %+v", got)
	}
}

func TestAMeetingReminderThatWaitsNamesWhatIsGoingOn(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{
		"prep": eventTask("prep", "Сборы в зал", 400, 20, false),
		"gym":  eventTask("gym", "Зал", 420, 40, false),
	}
	occs := []map[string]any{{"task_id": "prep"}, {"task_id": "gym"}}
	for range 3 {
		a.remindMeetingsSoon(ctx, p, time.UTC, time.Now().UTC(), byID, occs, 406, "2026-12-14")
	}
	got := decisionRuns(t, a, models.ThreadWatch)["Не напоминал о «Зал»: в это время идёт «Сборы в зал»"]
	if got.Repeats != 3 || got.Status != models.RunSkipped || got.Kind != kindMeeting {
		t.Errorf("the reminder that waited: %+v", got)
	}
}

func TestUsageIsSplitByTheModelOfEachStep(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, testChatID); err != nil {
		t.Fatal(err)
	}
	run, err := a.StartRun(ctx, models.AgentRun{ChatID: testChatID, Thread: models.ThreadDialog, Kind: "question", Title: "Когда был зал"})
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []models.AgentStep{
		{Kind: models.StepModel, Name: "big", Tokens: models.Tokens{PromptTokens: 1000, CostUSD: 0.01}},
		{Kind: models.StepModel, Name: "small", Tokens: models.Tokens{PromptTokens: 300, CostUSD: 0.001}},
		{Kind: models.StepTool, Name: "get_journal"},
		{Kind: models.StepModel, Name: "small", Model: "vendor/small", Tokens: models.Tokens{PromptTokens: 200, CostUSD: 0.0005}},
		{Kind: models.StepModel, Name: "big", Tokens: models.Tokens{PromptTokens: 1500, CostUSD: 0.02}},
	} {
		if _, err := a.AddStep(ctx, run.ID, step); err != nil {
			t.Fatal(err)
		}
	}
	usage, err := a.Usage(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range usage.Models {
		got = append(got, fmt.Sprintf("%s %d %d %.4f", m.Model, m.ModelCalls, m.PromptTokens, m.CostUSD))
	}
	if want := "big 2 2500 0.0300, small 1 300 0.0010, vendor/small 1 200 0.0005"; strings.Join(got, ", ") != want {
		t.Errorf("by model %v, want %s", got, want)
	}
	if usage.Today.ModelCalls != 4 || usage.Today.PromptTokens != 3000 {
		t.Errorf("today %+v", usage.Today)
	}
}
