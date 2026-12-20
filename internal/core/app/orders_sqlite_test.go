package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const otherChatID = int64(42)

type downSender struct{}

func (downSender) Send(string, string, []byte) error { return errors.New("kafka is down") }

func orderApp(t *testing.T) (*App, *recordingSender) {
	t.Helper()
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	return a, sender
}

func openOrder(t *testing.T, a *App, chatID int64, task string, nextAt *time.Time) models.Order {
	t.Helper()
	saved, err := a.SaveOrder(context.Background(), chatID, models.Order{Status: models.OrderOpen, Task: task, NextAt: nextAt})
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func orderRequests(t *testing.T, s *recordingSender) []contracts.AgentRequest {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.AgentRequest
	for i, topic := range s.topics {
		if topic != kafkax.TopicAgentRequests {
			continue
		}
		var req contracts.AgentRequest
		if err := json.Unmarshal(s.values[i], &req); err != nil {
			t.Fatal(err)
		}
		out = append(out, req)
	}
	return out
}

func TestANewOrderClosesOnlyTheOnesNobodyWillRetry(t *testing.T) {
	a, _ := orderApp(t)
	ctx := context.Background()
	if _, found, err := a.LatestOrder(ctx, testChatID); err != nil || found {
		t.Fatalf("an empty chat has an order: %v %v", found, err)
	}
	soon := time.Now().UTC().Add(time.Minute)
	retried := openOrder(t, a, testChatID, "перенести зал", &soon)
	first := openOrder(t, a, testChatID, "узнать вес", nil)
	second := openOrder(t, a, testChatID, "записать обед", nil)

	closed, err := a.GetOrder(ctx, testChatID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != models.OrderDropped || closed.ClosedAt == nil || closed.NextAt != nil {
		t.Errorf("the replaced order stayed alive: %+v", closed)
	}
	if kept, err := a.GetOrder(ctx, testChatID, retried.ID); err != nil || kept.Status != models.OrderOpen || kept.NextAt == nil {
		t.Errorf("an order with a retry ahead was closed: %+v %v", kept, err)
	}
	latest, found, err := a.LatestOrder(ctx, testChatID)
	if err != nil || !found || latest.ID != second.ID || latest.Status != models.OrderOpen || latest.ClosedAt != nil {
		t.Errorf("the latest order is %+v %v %v", latest, found, err)
	}
	recent, err := a.RecentOrders(ctx, testChatID, 2)
	if err != nil || len(recent) != 2 || recent[0].ID != second.ID || recent[1].ID != first.ID {
		t.Errorf("the recent orders are %+v %v", recent, err)
	}

	if _, _, err := a.EnsureProfile(ctx, otherChatID); err != nil {
		t.Fatal(err)
	}
	elsewhere := openOrder(t, a, otherChatID, "в другом чате", nil)
	if again, err := a.GetOrder(ctx, testChatID, second.ID); err != nil || again.Status != models.OrderOpen {
		t.Errorf("an order of another chat closed this one: %+v %v", again, err)
	}
	if elsewhere.ID == second.ID || elsewhere.ChatProfileID == second.ChatProfileID {
		t.Errorf("both chats share an order: %+v %+v", elsewhere, second)
	}
}

func TestAnOrderKeepsItsContentAndMovesBetweenStatuses(t *testing.T) {
	a, _ := orderApp(t)
	ctx := context.Background()
	replyTo := int64(77)
	soon := time.Now().UTC().Add(time.Minute)
	saved, err := a.SaveOrder(ctx, testChatID, models.Order{
		Status: models.OrderOpen, Task: "ответить про вес", Channel: contracts.ChannelTelegram, ReplyTo: &replyTo, MessageID: 5, NextAt: &soon,
		Said:   datatypes.JSONSlice[string]{"сколько я вешу"},
		Needs:  datatypes.JSONSlice[models.OrderNeed]{{ID: 1, Must: "назвать вес", Check: "в тексте есть число", Tool: "get_body"}},
		Format: datatypes.NewJSONType(models.OrderFormat{MaxWords: 20, NoQuestions: true}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == uuid.Nil || saved.CreatedAt.IsZero() || saved.UpdatedAt.IsZero() || saved.ChatProfileID == uuid.Nil {
		t.Fatalf("the core filled nothing in: %+v", saved)
	}
	loaded, err := a.GetOrder(ctx, testChatID, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Task != saved.Task || loaded.ReplyTo == nil || *loaded.ReplyTo != replyTo || loaded.MessageID != 5 ||
		len(loaded.Said) != 1 || len(loaded.Needs) != 1 || loaded.Needs[0].Tool != "get_body" || loaded.Format.Data().MaxWords != 20 || !loaded.Format.Data().NoQuestions ||
		loaded.Effects == nil || loaded.Rejected == nil || loaded.Attachments == nil || loaded.NextAt == nil {
		t.Errorf("the order came back different: %+v", loaded)
	}

	loaded.Attempts = 1
	loaded.LastReason = "не назвал вес"
	loaded.Effects = datatypes.JSONSlice[models.OrderEffect]{{Tool: "get_body", Output: "78 кг", At: time.Now().UTC()}}
	again, err := a.SaveOrder(ctx, testChatID, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != saved.ID || !again.CreatedAt.Equal(saved.CreatedAt) || again.Attempts != 1 || len(again.Effects) != 1 {
		t.Errorf("a save by ID made another order or lost data: %+v", again)
	}

	answered := again
	answered.Status = models.OrderAnswered
	answered.NextAt = &soon
	done, err := a.SaveOrder(ctx, testChatID, answered)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != models.OrderAnswered || done.ClosedAt == nil || done.NextAt != nil {
		t.Fatalf("an answered order is not closed: %+v", done)
	}
	closedAt := *done.ClosedAt
	time.Sleep(2 * time.Millisecond)
	done.LastReason = "ещё раз"
	repeated, err := a.SaveOrder(ctx, testChatID, done)
	if err != nil || repeated.ClosedAt == nil || !repeated.ClosedAt.Equal(closedAt) {
		t.Errorf("saving a closed order again moved its closing: %+v %v", repeated, err)
	}

	reopened := repeated
	reopened.Status = models.OrderOpen
	back, err := a.SaveOrder(ctx, testChatID, reopened)
	if err != nil || back.ClosedAt != nil {
		t.Errorf("an open order kept its closing: %+v %v", back, err)
	}
	stored, err := a.GetOrder(ctx, testChatID, saved.ID)
	if err != nil || stored.ClosedAt != nil || stored.Status != models.OrderOpen {
		t.Errorf("the reopened order is stored as %+v %v", stored, err)
	}

	dropped := stored
	dropped.Status = models.OrderDropped
	if gone, err := a.SaveOrder(ctx, testChatID, dropped); err != nil || gone.ClosedAt == nil {
		t.Errorf("a dropped order is not closed: %+v %v", gone, err)
	}
}

func TestAnOrderRejectsWhatDoesNotBelongToIt(t *testing.T) {
	a, _ := orderApp(t)
	ctx := context.Background()
	if _, err := a.SaveOrder(ctx, testChatID, models.Order{Status: "waiting"}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("an unknown status was saved: %v", err)
	}
	if _, err := a.SaveOrder(ctx, testChatID, models.Order{}); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("an order without a status was saved: %v", err)
	}
	mine := openOrder(t, a, testChatID, "моё", nil)
	if _, _, err := a.EnsureProfile(ctx, otherChatID); err != nil {
		t.Fatal(err)
	}
	theirs := openOrder(t, a, otherChatID, "чужое", nil)
	if theirs.ChatProfileID == mine.ChatProfileID {
		t.Fatal("the chats share a profile")
	}

	stolen := theirs
	stolen.ChatProfileID = uuid.Nil
	stolen.Task = "перехвачено"
	if _, err := a.SaveOrder(ctx, testChatID, stolen); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("an order of another profile was overwritten: %v", err)
	}
	moved := mine
	moved.ChatProfileID = theirs.ChatProfileID
	if _, err := a.SaveOrder(ctx, testChatID, moved); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("an order was moved to another profile: %v", err)
	}
	if _, err := a.GetOrder(ctx, testChatID, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("an order of another chat is visible: %v", err)
	}
	if _, err := a.GetOrder(ctx, testChatID, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown order is found: %v", err)
	}
	if _, err := a.SaveOrder(ctx, 7, models.Order{Status: models.OrderOpen}); !errors.Is(err, ErrNotFound) {
		t.Errorf("an order of an unknown chat was saved: %v", err)
	}
	if untouched, err := a.GetOrder(ctx, otherChatID, theirs.ID); err != nil || untouched.Task != "чужое" {
		t.Errorf("the other order changed: %+v %v", untouched, err)
	}
}

func TestADueOrderIsAskedOnceUntilItsLeaseEnds(t *testing.T) {
	a, sender := orderApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	past := now.Add(-time.Minute)
	order := openOrder(t, a, testChatID, "ответить", &past)
	order.Attempts = 2
	if order, err = a.SaveOrder(ctx, testChatID, order); err != nil {
		t.Fatal(err)
	}

	a.requestDueOrders(ctx, p, now)
	asked := orderRequests(t, sender)
	if len(asked) != 1 {
		t.Fatalf("a due order was asked %d times", len(asked))
	}
	got := asked[0]
	if got.Kind != models.KindOrder || got.CorrelationID != "order:"+order.ID.String()+":2" ||
		got.Context["order_id"] != order.ID.String() || got.Context["chat_id"] != float64(testChatID) {
		t.Errorf("the request is %+v", got)
	}

	a.requestDueOrders(ctx, p, now.Add(time.Minute))
	if n := len(orderRequests(t, sender)); n != 1 {
		t.Errorf("an order under lease was asked again: %d requests", n)
	}
	leased, err := a.GetOrder(ctx, testChatID, order.ID)
	if err != nil || leased.NextAt == nil || leased.NextAt.Sub(now) < 9*time.Minute || leased.NextAt.Sub(now) > 11*time.Minute {
		t.Errorf("the lease is %+v %v", leased.NextAt, err)
	}
	if leased.Status != models.OrderOpen || leased.Attempts != 2 {
		t.Errorf("the lease changed the order: %+v", leased)
	}

	a.requestDueOrders(ctx, p, now.Add(11*time.Minute))
	if n := len(orderRequests(t, sender)); n != 2 {
		t.Errorf("an order was not asked after the lease: %d requests", n)
	}
}

func TestOnlyDueOpenOrdersAreAsked(t *testing.T) {
	a, sender := orderApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	later := now.Add(time.Hour)
	waiting := openOrder(t, a, testChatID, "позже", &later)
	a.requestDueOrders(ctx, p, now)
	if n := len(orderRequests(t, sender)); n != 0 {
		t.Fatalf("an order that is not due was asked: %d", n)
	}

	waiting.Status = models.OrderAnswered
	if _, err := a.SaveOrder(ctx, testChatID, waiting); err != nil {
		t.Fatal(err)
	}
	a.requestDueOrders(ctx, p, now.Add(2*time.Hour))
	if n := len(orderRequests(t, sender)); n != 0 {
		t.Errorf("a closed order was asked: %d", n)
	}
}

func TestAFailedSendKeepsTheOrderDue(t *testing.T) {
	a, sender := orderApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	past := now.Add(-time.Minute)
	order := openOrder(t, a, testChatID, "ответить", &past)

	a.Prod = downSender{}
	a.requestDueOrders(ctx, p, now)
	kept, err := a.GetOrder(ctx, testChatID, order.ID)
	if err != nil || kept.NextAt == nil || !kept.NextAt.Equal(past) {
		t.Fatalf("a failed send moved the order: %+v %v", kept.NextAt, err)
	}

	a.Prod = sender
	a.requestDueOrders(ctx, p, now)
	if n := len(orderRequests(t, sender)); n != 1 {
		t.Errorf("the order was not asked after the failure: %d", n)
	}
}

func permitFor(order models.Order, text string) *models.Permit {
	return &models.Permit{Order: order.ID, Digest: models.TextDigest(text), Proofs: []models.Proof{{Need: "1", Quote: text}}}
}

func TestADialogAnswerNeedsAPermit(t *testing.T) {
	a, sender := orderApp(t)
	ctx := context.Background()
	if _, _, err := a.EnsureProfile(ctx, otherChatID); err != nil {
		t.Fatal(err)
	}
	mine := openOrder(t, a, testChatID, "ответить", nil)
	theirs := openOrder(t, a, otherChatID, "чужой заказ", nil)
	run := uuid.New()
	const text = "Вес сегодня 78 кг."
	send := func(chatID int64, in models.OutgoingMessage) error {
		_, err := a.SendMessage(ctx, chatID, contracts.ChannelTelegram, in)
		return err
	}
	dialog := func(permit *models.Permit, runID *uuid.UUID) models.OutgoingMessage {
		return models.OutgoingMessage{Text: text, Origin: models.OriginDialog, Permit: permit, RunID: runID}
	}

	for name, in := range map[string]models.OutgoingMessage{
		"no permit":      dialog(nil, &run),
		"another text":   dialog(permitFor(mine, "Другой текст."), &run),
		"another order":  dialog(permitFor(theirs, text), &run),
		"unknown order":  dialog(permitFor(models.Order{ID: uuid.New()}, text), &run),
		"no run":         dialog(permitFor(mine, text), nil),
		"empty proofs":   dialog(&models.Permit{Order: mine.ID, Digest: models.TextDigest(text)}, &run),
		"no origin":      {Text: text, Permit: permitFor(mine, text), RunID: &run},
		"unknown origin": {Text: text, Origin: "robot", Permit: permitFor(mine, text), RunID: &run},
	} {
		if err := send(testChatID, in); !errors.Is(err, models.ErrInvalid) {
			t.Errorf("%s: the message went out: %v", name, err)
		}
	}
	if err := send(otherChatID, dialog(permitFor(mine, text), &run)); !errors.Is(err, models.ErrInvalid) {
		t.Errorf("a permit of another chat was accepted: %v", err)
	}
	if n := len(sender.outgoing(t)); n != 0 {
		t.Fatalf("%d messages reached telegram without a permit", n)
	}

	padded := dialog(permitFor(mine, text), &run)
	padded.Text = "  " + text + "\n"
	if err := send(testChatID, padded); err != nil {
		t.Errorf("a permit does not cover the text with spaces around: %v", err)
	}
	out := sender.outgoing(t)
	if len(out) != 1 || out[0].ChatID != testChatID {
		t.Fatalf("telegram got %+v", out)
	}
	found, err := a.SearchDialog(ctx, testChatID, models.DialogQuery{Text: "78 кг"})
	if err != nil || len(found) != 1 || found[0].Origin != models.OriginDialog || found[0].RunID == nil || *found[0].RunID != run {
		t.Errorf("the answer is stored as %+v %v", found, err)
	}
}

func TestBackgroundMessagesNeedNoPermit(t *testing.T) {
	a, sender := orderApp(t)
	ctx := context.Background()
	for _, origin := range []string{models.OriginBackground, models.OriginButton, models.OriginForm} {
		if _, err := a.SendMessage(ctx, testChatID, contracts.ChannelTelegram, models.OutgoingMessage{Text: "Зал был 07:10–08:20.", Origin: origin}); err != nil {
			t.Errorf("%s: %v", origin, err)
		}
	}
	if n := len(sender.outgoing(t)); n != 3 {
		t.Errorf("telegram got %d messages, want 3", n)
	}
}
