package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestSilenceHoldsEveryKindOfMessage(t *testing.T) {
	s := eventStartingNow(t)
	until := time.Now().UTC().Add(time.Hour)
	muted := s.f.p
	muted.MutedUntil = &until
	for _, topic := range logic.MessageTopics() {
		if reason := s.f.a.writeHold(context.Background(), muted, s.f.loc, time.Now().UTC(), topic); reason == "" {
			t.Errorf("%s goes out despite the silence he asked for", topic)
		}
	}
}

func (s startingNow) muteFor(d time.Duration) {
	until := time.Now().UTC().Add(d)
	s.f.p.MutedUntil = &until
}

func TestAReminderHeAskedForComesThroughTheSilence(t *testing.T) {
	s := eventStartingNow(t)
	ctx := context.Background()
	if _, err := s.f.a.Snooze(ctx, testChatID, models.SnoozeRequest{Event: "Сборы в зал", Until: time.Now().UTC().Add(10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	s.muteFor(time.Hour)
	s.askAt(5 * time.Minute)
	if n := len(s.f.questions(t)); n != 0 {
		t.Fatalf("silent before the time he asked for: %d", n)
	}
	s.askAt(11 * time.Minute)
	if n := len(s.f.questions(t)); n != 1 {
		t.Fatalf("what he asked to be reminded of comes through: %d", n)
	}
	s.askAt(25 * time.Minute)
	if n := len(s.f.questions(t)); n != 1 {
		t.Fatalf("the repeats stay silent: %d", n)
	}
}

func TestADeferralReadFromHisWordsWaitsForTheSilenceToEnd(t *testing.T) {
	s := eventStartingNow(t)
	s.askAt(0)
	said := "начну через 10 минут"
	if _, err := s.f.a.AppendDialogMessage(context.Background(), testChatID, models.DialogAppend{Role: models.RoleUser, Content: &said}); err != nil {
		t.Fatal(err)
	}
	s.muteFor(20 * time.Minute)
	s.askAt(12 * time.Minute)
	if n := len(s.f.questions(t)); n != 1 {
		t.Fatalf("the silence holds it: %d", n)
	}
	s.askAt(22 * time.Minute)
	if n := len(s.f.questions(t)); n != 2 {
		t.Fatalf("and it comes once the silence is over: %d", n)
	}
}

func TestAPostponedReminderOfADealWithoutAQuestionComesThroughTheSilence(t *testing.T) {
	s := eventStartingNow(t)
	s.f.byID["lunch"] = eventTask("lunch", "Обед", s.minute+120, 30, false)
	until := time.Now().UTC().Add(20 * time.Minute)
	if err := upsertNote(s.f.a.DB, snoozeKey(testChatID, s.today, "lunch"), models.Snooze{TaskID: "lunch", Until: until, Asked: true}, nil); err != nil {
		t.Fatal(err)
	}
	s.muteFor(time.Hour)
	occs := []map[string]any{{"task_id": "lunch", "status": "pending"}}
	s.f.a.remindMeetingsSoon(context.Background(), s.f.p, s.f.loc, time.Now().UTC().Add(21*time.Minute), s.f.byID, occs, s.minute+21, s.today)
	var n int64
	s.f.a.DB.Model(&models.Intervention{}).Where("task_external_id = ?", "lunch").Count(&n)
	if n != 1 {
		t.Fatalf("the reminder he asked for is created: %d", n)
	}
}

func TestAPostponementThatCannotFireIsRefused(t *testing.T) {
	s := eventStartingNow(t)
	ctx := context.Background()
	for _, in := range []models.SnoozeRequest{
		{Event: "Сборы в зал", Until: time.Now().UTC().Add(26 * time.Hour)},
		{Event: "Английский", Until: time.Now().UTC().Add(10 * time.Minute)},
	} {
		if _, err := s.f.a.Snooze(ctx, testChatID, in); !errors.Is(err, models.ErrInvalid) || !strings.Contains(err.Error(), "tasks_create_task") {
			t.Errorf("%s until %v: a refusal that says how to remind, got %v", in.Event, in.Until, err)
		}
	}
}
