package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type startingNow struct {
	f      *gymFixture
	today  string
	minute int
}

func noonZone() string {
	offset := 12 - time.Now().UTC().Hour()
	if offset < -11 {
		offset += 24
	}
	return fmt.Sprintf("Etc/GMT%+d", -offset)
}

func atLocalNoon(t *testing.T, f *gymFixture) {
	t.Helper()
	f.p.Timezone = noonZone()
	loc, err := time.LoadLocation(f.p.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	f.loc = loc
	if err := f.a.DB.Model(&models.ChatProfile{}).Where("id = ?", f.p.ID).Update("timezone", f.p.Timezone).Error; err != nil {
		t.Fatal(err)
	}
}

func eventStartingNow(t *testing.T) startingNow {
	t.Helper()
	f, day := newOfflineFixture(t)
	atLocalNoon(t, f)
	today := logic.LocalDate(time.Now(), f.loc)
	minute := logic.LocalMinutes(time.Now(), f.loc)
	f.byID["prep"]["start_time_minutes"] = float64(minute - 2)
	day.occs[today] = day.occs[gymDate]
	return startingNow{f: f, today: today, minute: minute}
}

func (s startingNow) askAt(after time.Duration) {
	now := time.Now().UTC().Add(after)
	minute := s.minute + int(after/time.Minute)
	occs := []map[string]any{{"task_id": "prep", "status": "pending"}}
	d := s.f.a.eventDay(context.Background(), s.f.p, s.f.loc, now, s.today, s.f.byID, occs)
	s.f.a.askEventStarts(context.Background(), s.f.p, now, s.today, minute, d, occs)
}

func TestAPostponedEventHoldsItsStartQuestion(t *testing.T) {
	s := eventStartingNow(t)
	s.askAt(0)
	if n := len(s.f.questions(t)); n != 1 {
		t.Fatalf("the start is asked once: %d", n)
	}
	said := "начну через 20 минут"
	if _, err := s.f.a.AppendDialogMessage(context.Background(), testChatID, models.DialogAppend{Role: models.RoleUser, Content: &said}); err != nil {
		t.Fatal(err)
	}
	if q := s.f.questions(t)[0]; q.Answer == nil || *q.Answer != models.AnswerNo {
		t.Fatalf("putting it off means not yet: %+v", q)
	}
	s.askAt(15 * time.Minute)
	if n := len(s.f.questions(t)); n != 1 {
		t.Fatalf("nothing is asked before the time he gave: %d", n)
	}
	s.askAt(21 * time.Minute)
	if n := len(s.f.questions(t)); n != 2 {
		t.Fatalf("the question comes back at the time he gave: %d", n)
	}
}

func TestOneEventCanBePostponedByName(t *testing.T) {
	s := eventStartingNow(t)
	until := time.Now().UTC().Add(40 * time.Minute)
	snooze, err := s.f.a.Snooze(context.Background(), testChatID, models.SnoozeRequest{Event: "Сборы в зал", Until: until})
	if err != nil || snooze.TaskID != "prep" {
		t.Fatalf("snooze %+v %v", snooze, err)
	}
	s.askAt(10 * time.Minute)
	if n := len(s.f.questions(t)); n != 0 {
		t.Fatalf("a postponed event is not asked about: %d", n)
	}
	list, err := s.f.a.BotMessages(context.Background(), testChatID)
	if err != nil || len(list.Snoozed) != 1 || list.Snoozed[0].Title != "Сборы в зал" || len(list.Kinds) != len(logic.MessageTopics()) {
		t.Fatalf("messages %+v %v", list, err)
	}
}

func TestAPostponedEventWithoutAStartQuestionIsRemindedAtThatTime(t *testing.T) {
	s := eventStartingNow(t)
	lunch := eventTask("lunch", "Обед", s.minute+120, 30, false)
	s.f.byID["lunch"] = lunch
	ctx := context.Background()
	until := time.Now().UTC().Add(20 * time.Minute)
	if err := upsertNote(s.f.a.DB, snoozeKey(testChatID, s.today, "lunch"), models.Snooze{TaskID: "lunch", Until: until}, nil); err != nil {
		t.Fatal(err)
	}
	occs := []map[string]any{{"task_id": "lunch", "status": "pending"}}
	remind := func(after time.Duration) int64 {
		s.f.a.remindMeetingsSoon(ctx, s.f.p, s.f.loc, time.Now().UTC().Add(after), s.f.byID, occs, s.minute+int(after/time.Minute), s.today)
		var n int64
		s.f.a.DB.Model(&models.Intervention{}).Where("task_external_id = ?", "lunch").Count(&n)
		return n
	}
	if n := remind(10 * time.Minute); n != 0 {
		t.Fatalf("nothing before the time he gave: %d", n)
	}
	if n := remind(21 * time.Minute); n != 1 {
		t.Fatalf("the reminder comes at the time he gave: %d", n)
	}
}
