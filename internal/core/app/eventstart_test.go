package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const gymDate = "2026-12-09"

type gymFixture struct {
	a     *App
	out   *recordingSender
	p     models.ChatProfile
	loc   *time.Location
	byID  map[string]map[string]any
	occs  []map[string]any
	start time.Time
}

func newGymFixture(t *testing.T) *gymFixture {
	t.Helper()
	a := sqliteApp(t, "")
	out := &recordingSender{}
	a.Prod = out
	a.Cfg.EventStartRepeatMin = 10
	a.Cfg.EventStartMaxAsks = 3
	p, _, err := a.EnsureProfile(context.Background(), testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	prep := eventTask("prep", "Сборы в зал", 400, 30, false)
	prep["confirm_start"] = true
	prep["activity_kind"] = "unplanned"
	gym := eventTask("gym", "Зал", 430, 70, false)
	gym["measured_by"] = "workout"
	road := eventTask("road", "Дорога из зала", 500, 30, false)
	road["activity_kind"] = "unplanned"
	work := eventTask("work", "Работа", 600, 540, true)
	byID := map[string]map[string]any{"prep": prep, "gym": gym, "road": road, "work": work}
	occs := []map[string]any{{"task_id": "prep"}, {"task_id": "gym"}, {"task_id": "road"}, {"task_id": "work"}}
	return &gymFixture{a: a, out: out, p: p, loc: loc, byID: byID, occs: occs, start: time.Date(2026, 12, 9, 0, 0, 0, 0, loc)}
}

func (f *gymFixture) at(minute int) time.Time {
	return f.start.Add(time.Duration(minute) * time.Minute).UTC()
}

func (f *gymFixture) day(minute int) logic.EventDay {
	return f.a.eventDay(context.Background(), f.p, f.loc, f.at(minute), gymDate, f.byID, f.occs)
}

func (f *gymFixture) tick(minute int) logic.EventDay {
	d := f.day(minute)
	f.a.askEventStarts(context.Background(), f.p, f.at(minute), gymDate, minute, d, f.occs)
	return d
}

func (f *gymFixture) questions(t *testing.T) []models.BotQuestion {
	t.Helper()
	var qs []models.BotQuestion
	if err := f.a.DB.Order("asked_at").Find(&qs).Error; err != nil {
		t.Fatal(err)
	}
	return qs
}

func (f *gymFixture) outgoing(t *testing.T) []contracts.TgOutgoing {
	t.Helper()
	f.out.mu.Lock()
	defer f.out.mu.Unlock()
	var msgs []contracts.TgOutgoing
	for i, topic := range f.out.topics {
		if topic != kafkax.TopicTgOutgoing {
			continue
		}
		var m contracts.TgOutgoing
		if err := json.Unmarshal(f.out.values[i], &m); err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func (f *gymFixture) press(t *testing.T, q models.BotQuestion, answer string, minute int) {
	t.Helper()
	upd := contracts.TgUpdate{ChatID: testChatID, MessageID: 77, CallbackID: "cb", CallbackData: logic.QuestionCallback(q.ID.String(), answer), Date: f.at(minute)}
	b, _ := json.Marshal(upd)
	if err := f.a.HandleKafka(context.Background(), kafkax.TopicTgUpdates, nil, b); err != nil {
		t.Fatal(err)
	}
}

func TestStartQuestionIsAskedAtPlannedTimeAndRepeated(t *testing.T) {
	f := newGymFixture(t)
	f.tick(399)
	if n := len(f.questions(t)); n != 0 {
		t.Fatalf("before 06:40 nothing is asked, got %d", n)
	}
	f.tick(400)
	f.tick(405)
	qs := f.questions(t)
	if len(qs) != 1 {
		t.Fatalf("one question at 06:40 and no repeat after 5 minutes, got %d", len(qs))
	}
	msgs := f.outgoing(t)
	if len(msgs) != 1 || !strings.Contains(msgs[0].Text, "Начал собираться?") || !strings.Contains(msgs[0].Text, "06:40") {
		t.Fatalf("question text %+v", msgs)
	}
	if len(msgs[0].Buttons) != 2 || msgs[0].Buttons[0].Data != logic.QuestionCallback(qs[0].ID.String(), "yes") {
		t.Fatalf("question needs yes/no buttons: %+v", msgs[0].Buttons)
	}
	if msgs[0].CorrelationID != correlationQuestion+qs[0].ID.String() {
		t.Fatalf("correlation %q", msgs[0].CorrelationID)
	}

	sent, _ := json.Marshal(contracts.TgSent{CorrelationID: msgs[0].CorrelationID, ChatID: testChatID, MessageID: 501})
	if err := f.a.HandleKafka(context.Background(), kafkax.TopicTgSent, nil, sent); err != nil {
		t.Fatal(err)
	}
	if q := f.questions(t)[0]; q.TelegramMessageID == nil || *q.TelegramMessageID != 501 {
		t.Fatalf("telegram message id of the question: %+v", q.TelegramMessageID)
	}

	f.tick(410)
	f.tick(420)
	f.tick(429)
	f.tick(430)
	qs = f.questions(t)
	if len(qs) != 2 {
		t.Fatalf("a question left without an answer is repeated once, got %d", len(qs))
	}
	if want := "«Сборы в зал»: ты не ответил, по плану осталось 20 мин. Уже начал? Больше сегодня не спрошу."; qs[1].Body != want {
		t.Fatalf("repeat text %q", qs[1].Body)
	}
}

func TestStartQuestionKeepsAskingWhileHeAnswersNotYet(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	f.press(t, f.questions(t)[0], "no", 401)
	f.tick(411)
	f.press(t, f.questions(t)[1], "no", 412)
	f.tick(422)
	f.tick(429)
	qs := f.questions(t)
	if len(qs) != 3 {
		t.Fatalf("three questions within the limit, got %d", len(qs))
	}
	bodies := map[string]bool{}
	for _, q := range qs {
		bodies[q.Body] = true
	}
	if len(bodies) != 3 {
		t.Fatalf("no question repeats another word for word: %v", bodies)
	}
	if strings.Contains(qs[1].Body, "Больше сегодня") || !strings.Contains(qs[2].Body, "Больше сегодня не спрошу") {
		t.Fatalf("only the last one promises silence: %q, %q", qs[1].Body, qs[2].Body)
	}
	f.press(t, qs[2], "no", 423)
	msgs := f.outgoing(t)
	if last := msgs[len(msgs)-1].Text; !strings.Contains(last, "Больше сегодня не спрошу") {
		t.Fatalf("after the last question nothing more is promised: %q", last)
	}
}

func TestTheAgentKnowsWhenTheStartQuestionComesAgain(t *testing.T) {
	f := newGymFixture(t)
	asks := func(minute int) string {
		return strings.Join(f.a.nextStartAsks(context.Background(), f.p, f.loc, f.at(minute), gymDate, f.day(minute), f.occs), "\n")
	}
	if got := asks(399); got != "" {
		t.Fatalf("nothing was asked yet: %q", got)
	}
	f.tick(400)
	f.press(t, f.questions(t)[0], "no", 402)
	if got := asks(403); !strings.Contains(got, "«Сборы в зал» придёт снова в 06:52") {
		t.Fatalf("after a no the next question is ten minutes away: %q", got)
	}
	f.tick(412)
	f.press(t, f.questions(t)[1], "no", 425)
	if got := asks(426); !strings.Contains(got, "сегодня больше не придёт") {
		t.Fatalf("the next one would fall past the plan: %q", got)
	}
	if got := asks(431); got != "" {
		t.Fatalf("the time of the event is over: %q", got)
	}
}

func TestYesButtonRecordsStartAndStopsQuestions(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	q := f.questions(t)[0]
	f.press(t, q, "yes", 403)

	var runs []models.EventRun
	f.a.DB.Find(&runs)
	if len(runs) != 1 || runs[0].TaskID != "prep" || !runs[0].StartedAt.Equal(f.at(403)) || runs[0].Source != models.EventRunSourceButton {
		t.Fatalf("event run %+v", runs)
	}
	msgs := f.outgoing(t)
	last := msgs[len(msgs)-1]
	if !strings.Contains(last.Text, "«Сборы в зал» начат в 06:43") || last.ReplyToMessageID == nil || *last.ReplyToMessageID != 77 {
		t.Fatalf("confirmation %+v", last)
	}

	f.press(t, q, "yes", 404)
	f.a.DB.Find(&runs)
	if len(runs) != 1 || len(f.outgoing(t)) != len(msgs) {
		t.Fatal("a second press on the same question changes nothing")
	}

	d := f.tick(415)
	if n := len(f.questions(t)); n != 1 {
		t.Fatalf("after yes the question is not repeated, got %d", n)
	}
	if !d.ChainRealized("gym") {
		t.Fatal("the whole gym chain follows the confirmed start")
	}
	if title, busy := f.day(505).Busy(f.at(505)); !busy || title != "Зал" {
		t.Fatalf("started at 06:43, the gym runs past its planned 08:20 while the band has no workout yet: %q %v", title, busy)
	}

	var dialog []models.DialogMessage
	f.a.DB.Where("role = ?", models.RoleUser).Find(&dialog)
	if len(dialog) != 1 || *dialog[0].Content != "Да, начал" {
		t.Fatalf("the press is kept in the dialog for the agent: %+v", dialog)
	}
}

func TestTheAppPressesTheSameStartButtons(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	q := f.questions(t)[0]
	var asked models.DialogMessage
	if err := f.a.DB.Where("role = ? AND buttons IS NOT NULL", models.RoleAssistant).First(&asked).Error; err != nil {
		t.Fatalf("the question keeps its buttons for the app: %v", err)
	}
	if !strings.Contains(string(asked.Buttons), logic.QuestionCallback(q.ID.String(), "yes")) || !strings.Contains(string(asked.Buttons), "Ещё нет") {
		t.Fatalf("buttons of the question %s", asked.Buttons)
	}
	sent, _ := json.Marshal(contracts.TgSent{CorrelationID: correlationQuestion + q.ID.String(), ChatID: testChatID, MessageID: 501, DialogID: asked.ID.String()})
	if err := f.a.HandleKafka(context.Background(), kafkax.TopicTgSent, nil, sent); err != nil {
		t.Fatal(err)
	}
	before := len(f.outgoing(t))
	upd := contracts.TgUpdate{ChatID: testChatID, CallbackData: logic.QuestionCallback(q.ID.String(), "yes"), Channel: contracts.ChannelApp, Date: f.at(402)}
	b, _ := json.Marshal(upd)
	if err := f.a.HandleKafka(context.Background(), kafkax.TopicTgUpdates, nil, b); err != nil {
		t.Fatal(err)
	}
	var runs []models.EventRun
	f.a.DB.Find(&runs)
	if len(runs) != 1 || !runs[0].StartedAt.Equal(f.at(402)) {
		t.Fatalf("the press in the app records the start like Telegram does: %+v", runs)
	}
	var now models.DialogMessage
	f.a.DB.Where("id = ?", asked.ID).First(&now)
	if len(now.Buttons) != 0 {
		t.Fatalf("answered buttons stay: %s", now.Buttons)
	}
	msgs := f.outgoing(t)[before:]
	var unbuttoned, confirmed bool
	for _, m := range msgs {
		unbuttoned = unbuttoned || (m.EditMessageID == 501 && len(m.Buttons) == 0 && len(m.Keyboard) == 0)
		confirmed = confirmed || strings.Contains(m.Text, "начат в 06:42")
	}
	if !unbuttoned || !confirmed {
		t.Fatalf("Telegram loses the buttons and gets the same confirmation: %+v", msgs)
	}
	var pressed []models.DialogMessage
	f.a.DB.Where("role = ?", models.RoleUser).Find(&pressed)
	if len(pressed) != 1 || pressed[0].Text() != "Да, начал" {
		t.Fatalf("the press is kept in the dialog: %+v", pressed)
	}
}

func TestNoButtonFreesThePlannedWindow(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	if _, busy := f.day(405).Busy(f.at(405)); !busy {
		t.Fatal("by plan the preparation keeps the user busy")
	}
	f.press(t, f.questions(t)[0], "no", 402)
	if _, busy := f.day(405).Busy(f.at(405)); busy {
		t.Fatal("the user said he has not started: nudges are allowed again")
	}
	msgs := f.outgoing(t)
	if !strings.Contains(msgs[len(msgs)-1].Text, "Спрошу ещё раз через 10 мин") {
		t.Fatalf("no-answer reply %q", msgs[len(msgs)-1].Text)
	}
	f.tick(410)
	if n := len(f.questions(t)); n != 1 {
		t.Fatalf("10 minutes count from the answer, got %d questions", n)
	}
	f.tick(412)
	if n := len(f.questions(t)); n != 2 {
		t.Fatalf("asked again 10 minutes after the answer, got %d questions", n)
	}
}

func TestTypedYesAnswersTheQuestion(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	f.a.DB.Model(&models.BotQuestion{}).Where("1 = 1").Update("asked_at", time.Now().UTC().Add(-2*time.Minute))
	text := "да, уже"
	if _, err := f.a.AppendDialogMessage(context.Background(), testChatID, models.DialogAppend{Role: models.RoleUser, Content: &text}); err != nil {
		t.Fatal(err)
	}
	q := f.questions(t)[0]
	if q.Answer == nil || *q.Answer != models.AnswerYes {
		t.Fatalf("typed yes right after the question answers it: %+v", q.Answer)
	}
	var run models.EventRun
	if err := f.a.DB.First(&run).Error; err != nil || run.Source != models.EventRunSourceChat {
		t.Fatalf("event run from chat: %+v %v", run, err)
	}
	other := "расскажи, что у меня сегодня по плану"
	if _, err := f.a.AppendDialogMessage(context.Background(), testChatID, models.DialogAppend{Role: models.RoleUser, Content: &other}); err != nil {
		t.Fatal(err)
	}
}

func TestGymCountsAsUsefulActivityForStallNudges(t *testing.T) {
	f := newGymFixture(t)
	f.a.Cfg.StallGapMin = 60
	ctx := context.Background()
	healthBatch(t, f.a, "gym", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"strength_training"}`)
	tasks := map[string]map[string]any{"t1": {"id": "t1", "title": "Диплом", "progress": "needs_action"}}
	for k, v := range f.byID {
		if k != "road" {
			tasks[k] = v
		}
	}
	occs := []map[string]any{{"task_id": "t1"}, {"task_id": "prep"}, {"task_id": "gym"}, {"task_id": "work"}}
	f.p.MorningPlanMin = 360
	minute := 540
	now := f.at(minute)
	d := f.a.eventDay(ctx, f.p, f.loc, now, gymDate, tasks, occs)
	last := f.a.lastActivityAt(ctx, d, now)
	if !last.Equal(time.Date(2026, 12, 9, 3, 25, 0, 0, time.UTC)) {
		t.Fatalf("last useful activity is the end of the workout, got %s", last)
	}
	f.a.maybeStallNudge(ctx, f.p, f.loc, now, tasks, occs, gymDate, minute, d)
	if n := len(laptopRestNudges(t, f.a)); n != 0 {
		t.Fatalf("35 minutes after the gym is not a stall, got %d", n)
	}
}

func TestLateWorkoutRefutesAStallNudge(t *testing.T) {
	f := newGymFixture(t)
	ctx := context.Background()
	src, ext := models.SourceTasks, "t1"
	ld, _ := models.ParseDate(gymDate)
	msgID := int64(900)
	iv := models.Intervention{
		ChatProfileID: f.p.ID, Kind: models.KindQuestion, TriggeredBy: models.TriggerSchedule,
		TaskSource: &src, TaskExternalID: &ext, Body: "Два часа без помидоров — пора за работу.", Tone: models.ToneNeutral,
		SentAt: f.at(540), WindowEndsAt: f.at(600), Outcome: models.OutcomePending, LocalDate: ld, TelegramMessageID: &msgID,
	}
	if err := f.a.DB.Create(&iv).Error; err != nil {
		t.Fatal(err)
	}
	f.a.recordClaim(ctx, &iv, "stall_nudge", f.at(400), f.at(540), f.day(540))
	var claim models.NudgeClaim
	if err := f.a.DB.First(&claim).Error; err != nil {
		t.Fatal(err)
	}
	if !claim.ClaimFrom.Equal(f.at(530)) {
		t.Fatalf("the plan ended the gym chain at 08:50, so the claim starts there: %s", claim.ClaimFrom.In(f.loc))
	}

	f.a.DB.Model(&models.NudgeClaim{}).Where("id = ?", claim.ID).Update("claim_from", f.at(400))
	f.a.correctClaims(ctx, f.p, f.loc, f.at(541), f.day(541))
	if n := len(f.outgoing(t)); n != 0 {
		t.Fatalf("nothing refutes the claim yet, got %d messages", n)
	}

	healthBatch(t, f.a, "late", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"strength_training"}`)
	f.a.correctClaims(ctx, f.p, f.loc, f.at(560), f.day(560))
	msgs := f.outgoing(t)
	if len(msgs) != 1 {
		t.Fatalf("one correction, got %d", len(msgs))
	}
	if !strings.Contains(msgs[0].Text, "Поправка") || !strings.Contains(msgs[0].Text, "простой") || msgs[0].ReplyToMessageID == nil || *msgs[0].ReplyToMessageID != msgID {
		t.Fatalf("correction %+v", msgs[0])
	}
	f.a.correctClaims(ctx, f.p, f.loc, f.at(570), f.day(570))
	if n := len(f.outgoing(t)); n != 1 {
		t.Fatalf("a claim is corrected once, got %d messages", n)
	}
	f.a.DB.First(&claim, "id = ?", claim.ID)
	if claim.CorrectedAt == nil || claim.Correction == nil {
		t.Fatal("the correction is stored on the claim")
	}
}

func TestMarkEventStartedByTaskID(t *testing.T) {
	f := newGymFixture(t)
	f.tick(400)
	started := time.Now().UTC().Add(-5 * time.Minute)
	run, err := f.a.MarkEventStarted(context.Background(), testChatID, models.EventStartRequest{TaskID: "prep", StartedAt: &started})
	if err != nil {
		t.Fatal(err)
	}
	if run.TaskID != "prep" || run.Source != models.EventRunSourceChat || run.ID == uuid.Nil {
		t.Fatalf("run %+v", run)
	}
	future := time.Now().UTC().Add(time.Hour)
	if _, err := f.a.MarkEventStarted(context.Background(), testChatID, models.EventStartRequest{TaskID: "prep", StartedAt: &future}); err == nil {
		t.Fatal("a start in the future is refused")
	}
}
