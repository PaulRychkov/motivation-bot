package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func unlockedAt(t *testing.T, a *App, at time.Time) {
	t.Helper()
	ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneUnlocked, OccurredAt: at.UTC(), Detail: []byte("{}")}
	if err := a.DB.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
}

func phoneSaid(t *testing.T, a *App, kind string, at time.Time) {
	t.Helper()
	ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: kind, Package: "com.xiaomi.wearable", OccurredAt: at.UTC(), Detail: []byte("{}")}
	if err := a.DB.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
}

func morningPlan(t *testing.T, f *gymFixture, minute int) *models.Intervention {
	t.Helper()
	iv, err := f.a.createIntervention(context.Background(), f.p, f.loc, f.at(minute), createParams{Kind: models.KindMorningPlan, TriggeredBy: models.TriggerSchedule})
	if err != nil {
		t.Fatal(err)
	}
	return iv
}

func TestNothingIsWrittenBeforeHeWakesUp(t *testing.T) {
	f := newGymFixture(t)
	unlockedAt(t, f.a, f.at(90))
	f.tick(400)
	if n := len(f.questions(t)); n != 0 {
		t.Fatalf("asked %d times while he sleeps", n)
	}
	if morningPlan(t, f, 360) != nil {
		t.Fatal("the morning plan went to a sleeping man")
	}
	unlockedAt(t, f.a, f.at(424))
	if morningPlan(t, f, 426) == nil {
		t.Fatal("the morning plan did not come after he woke")
	}
}

func TestANightInTwoPiecesIsNotOverWhileTheLastOneLasts(t *testing.T) {
	for name, pieces := range map[string][2][2]int{"soon asleep again": {{110, 163}, {217, 237}}, "two hours awake": {{60, 113}, {240, 260}}} {
		f := newGymFixture(t)
		unlockedAt(t, f.a, f.at(50))
		handedOver := f.at(pieces[1][1]).Add(27 * time.Second).UnixMilli()
		for i, piece := range pieces {
			detail := fmt.Sprintf(`{"end":%q,"record_id":"%d","modified_ms":%d}`, f.at(piece[1]).UTC().Format(time.RFC3339), i, handedOver)
			ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneSleep, OccurredAt: f.at(piece[0]).UTC(), Detail: []byte(detail)}
			if err := f.a.DB.Create(&ev).Error; err != nil {
				t.Fatal(err)
			}
		}
		f.tick(400)
		if n := len(f.questions(t)); n != 0 {
			t.Errorf("%s: asked %d times while he sleeps", name, n)
		}
	}
}

func TestAnAppOpenedOnALockedPhoneIsNotHim(t *testing.T) {
	f := newGymFixture(t)
	unlockedAt(t, f.a, f.at(90))
	phoneSaid(t, f.a, logic.PhoneLocked, f.at(95))
	for _, minute := range []int{395, 400, 424} {
		phoneSaid(t, f.a, logic.PhoneAppResumed, f.at(minute))
		phoneSaid(t, f.a, logic.PhoneAppPaused, f.at(minute))
	}
	f.tick(400)
	if n := len(f.questions(t)); n != 0 {
		t.Fatalf("asked %d times while he sleeps", n)
	}
	if morningPlan(t, f, 426) != nil {
		t.Fatal("the phone reading the band was taken for him")
	}
	unlockedAt(t, f.a, f.at(500))
	phoneSaid(t, f.a, logic.PhoneAppResumed, f.at(501))
	if morningPlan(t, f, 502) == nil {
		t.Fatal("he unlocked the phone, the plan is due")
	}
}

func TestAnUnansweredQuestionIsNotRepeatedWithoutASignOfHim(t *testing.T) {
	f := newGymFixture(t)
	unlockedAt(t, f.a, f.at(90))
	unlockedAt(t, f.a, f.at(398))
	f.tick(400)
	f.tick(411)
	f.tick(422)
	if n := len(f.questions(t)); n != 1 {
		t.Fatalf("a batch of %d questions nobody saw", n)
	}
	unlockedAt(t, f.a, f.at(423))
	f.tick(424)
	if n := len(f.questions(t)); n != 2 {
		t.Fatalf("he is up, the question repeats: %d", n)
	}
}

func TestEveryKindHasItsOwnSwitch(t *testing.T) {
	f := newGymFixture(t)
	ctx := context.Background()
	p, err := f.a.UpdateProfile(ctx, testChatID, map[string]any{"messages": map[string]any{"event_question": false, "praise": false}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal([]string(p.MessagesOff), []string{logic.TopicPraise, logic.TopicEventQuestion}) {
		t.Fatalf("switched off %v", p.MessagesOff)
	}
	f.p = p
	f.tick(400)
	if n := len(f.questions(t)); n != 0 {
		t.Fatalf("a switched off question was asked: %d", n)
	}
	if err := f.a.schedulePraise(ctx, logic.PraiseTask{Ref: logic.TaskRef{Source: models.SourceTasks, ExternalID: "job"}, Title: "Поиск работы"}, f.at(400)); err != nil {
		t.Fatal(err)
	}
	var praised int64
	f.a.DB.Model(&models.Intervention{}).Where("kind = ?", models.KindPraise).Count(&praised)
	if praised != 0 {
		t.Fatal("praise is switched off")
	}
	if f.p, err = f.a.UpdateProfile(ctx, testChatID, map[string]any{"messages": map[string]any{"event_question": true}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal([]string(f.p.MessagesOff), []string{logic.TopicPraise}) {
		t.Fatalf("switched off %v", f.p.MessagesOff)
	}
	f.tick(400)
	if n := len(f.questions(t)); n != 1 {
		t.Fatalf("switched back on: %d", n)
	}
	for _, bad := range []any{map[string]any{"nonsense": false}, map[string]any{"praise": "no"}, "praise"} {
		if _, err := f.a.UpdateProfile(ctx, testChatID, map[string]any{"messages": bad}); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestAMuteHoldsAWaitingMessageUntilItEnds(t *testing.T) {
	f := newGymFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	iv, err := f.a.createIntervention(ctx, f.p, f.loc, now, createParams{Kind: models.KindFreePing, TriggeredBy: models.TriggerSchedule})
	if err != nil || iv == nil {
		t.Fatalf("intervention %v %v", iv, err)
	}
	if _, err := f.a.UpdateProfile(ctx, testChatID, map[string]any{"muted_until": now.Add(time.Hour).Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	resp, _ := json.Marshal(contracts.AgentResponse{CorrelationID: iv.ID.String(), Text: "Привет"})
	if err := f.a.HandleAgentResponse(ctx, resp); err != nil {
		t.Fatal(err)
	}
	if n := len(f.outgoing(t)); n != 0 {
		t.Fatalf("%d messages after he asked not to write", n)
	}
	if _, err := f.a.UpdateProfile(ctx, testChatID, map[string]any{"muted_until": nil}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.HandleAgentResponse(ctx, resp); err != nil {
		t.Fatal(err)
	}
	if msgs := f.outgoing(t); len(msgs) != 1 || msgs[0].Text != "Привет" {
		t.Fatalf("after the mute %+v", msgs)
	}
}

func TestARefusalStopsTheStartQuestions(t *testing.T) {
	for _, said := range []string{"не пойду", "отмена", "сегодня пропущу"} {
		f := newGymFixture(t)
		ctx := context.Background()
		f.tick(400)
		q := f.questions(t)[0]
		messageID := int64(700)
		sent, _ := json.Marshal(contracts.TgSent{CorrelationID: correlationQuestion + q.ID.String(), ChatID: testChatID, MessageID: messageID})
		if err := f.a.HandleKafka(ctx, kafkax.TopicTgSent, nil, sent); err != nil {
			t.Fatal(err)
		}
		if err := f.a.answerQuestionByText(f.a.DB, f.p, &said, replyRef{telegram: &messageID}); err != nil {
			t.Fatal(err)
		}
		d := f.tick(411)
		f.tick(422)
		f.tick(432)
		if n := len(f.questions(t)); n != 1 {
			t.Errorf("%q: asked again, %d questions", said, n)
		}
		if !d.CalledOff["prep"] || !d.CalledOff["gym"] {
			t.Errorf("%q: called off %v", said, d.CalledOff)
		}
	}
}

func TestNotNowPutsTheStartQuestionOff(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	f.a.DB.Model(&models.BotQuestion{}).Where("1 = 1").Update("asked_at", time.Now().UTC().Add(-2*time.Minute))
	said := "не сейчас"
	if err := f.a.deferOnReply(f.a.DB, f.p, &said); err != nil {
		t.Fatal(err)
	}
	put, deferred := f.a.snoozed(context.Background(), testChatID, gymDate, "prep")
	wait := time.Until(put.Until)
	if !deferred || wait < 25*time.Minute || wait > 31*time.Minute {
		t.Fatalf("put off for %s, %v", wait, deferred)
	}
	if q := f.questions(t)[0]; q.Answer == nil || *q.Answer != models.AnswerNo {
		t.Fatalf("the question stays open: %+v", q)
	}
}

func TestASkippedGymStopsTheQuestionAboutGettingReady(t *testing.T) {
	f := newGymFixture(t)
	f.occs = []map[string]any{{"task_id": "prep", "status": "pending"}, {"task_id": "gym", "status": "skipped"}, {"task_id": "road"}, {"task_id": "work"}}
	f.tick(400)
	f.tick(415)
	if n := len(f.questions(t)); n != 0 {
		t.Fatalf("asked about a skipped gym %d times", n)
	}
}

func (w *dayWorld) ask(date string, minute int) []models.BotQuestion {
	ctx := context.Background()
	byID := map[string]map[string]any{}
	for _, task := range w.tasks {
		byID[task["id"].(string)] = task
	}
	now := w.on(date, 0, minute).UTC()
	occs := w.occurrences(date, "")
	d := w.a.eventDay(ctx, w.p, w.loc, now, date, byID, occs)
	w.a.askEventStarts(ctx, w.p, now, date, minute, d, occs)
	var qs []models.BotQuestion
	w.a.DB.Where("local_date = ?", date).Find(&qs)
	return qs
}

func TestATrainingAlreadyDoneIsNotAskedAbout(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	w.worked = func(string) bool { return false }
	const date = "2026-12-09"
	w.told(date, "confirmed", "Спина")
	if qs := w.ask(date, 400); len(qs) != 0 {
		t.Fatalf("asked %d times after the training was told", len(qs))
	}
}

func TestTheGymIsClosedByAnyTrainingOfTheDay(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	ctx := context.Background()
	now := time.Now().UTC()
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	yesterday := w.on(date, 0, 0).AddDate(0, 0, -1).Format("2006-01-02")
	w.told(date, "confirmed", "Грудь")
	w.health(t, logic.PhoneWorkout, w.on(yesterday, 18, 0), w.on(yesterday, 19, 0), now)
	w.statuses[yesterday+"/gym"] = "missed"

	w.a.proactiveTick(ctx)
	for _, want := range []string{"complete " + date + "/gym", "complete " + yesterday + "/gym"} {
		if !slices.Contains(w.completed, want) {
			t.Errorf("no %q in %v", want, w.completed)
		}
	}
	if len(w.completed) != 2 {
		t.Errorf("only the gym is closed: %v", w.completed)
	}
	w.statuses[date+"/gym"] = "pending"
	w.a.proactiveTick(ctx)
	if len(w.completed) != 2 {
		t.Errorf("what he reopened stays open: %v", w.completed)
	}
}

func TestAWalkDoesNotCloseTheGym(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	ctx := context.Background()
	now := time.Now().UTC()
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	yesterday := w.on(date, 0, 0).AddDate(0, 0, -1).Format("2006-01-02")
	detail, _ := json.Marshal(map[string]any{"record_id": "walk", "end": w.on(yesterday, 8, 0).UTC().Format(time.RFC3339Nano), "exercise": "walking"})
	ev := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneWorkout, OccurredAt: w.on(yesterday, 7, 30).UTC(), Detail: detail}
	if err := w.a.DB.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
	w.a.proactiveTick(ctx)
	if len(w.completed) != 0 {
		t.Errorf("a walk closed %v", w.completed)
	}
}

func TestAHeldDayReportComesAfterTheNight(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	p := models.ChatProfile{ID: uuid.New(), CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, loc)}
	for hour, want := range map[int]string{10: "2026-12-08", 23: ""} {
		due, ok := heldDayReport(p, loc, time.Date(2026, 12, 9, hour, 0, 0, 0, loc), 22*60)
		if got := due.LocalDate; got != want || ok != (want != "") {
			t.Errorf("at %s:00 carried %q", strconv.Itoa(hour), got)
		}
	}
	p.CreatedAt = time.Date(2026, 12, 9, 9, 0, 0, 0, loc)
	if _, ok := heldDayReport(p, loc, time.Date(2026, 12, 9, 10, 0, 0, 0, loc), 22*60); ok {
		t.Error("a new chat has no yesterday")
	}
}
