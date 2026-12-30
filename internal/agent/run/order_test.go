package run

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func noteJudge(matter string) string {
	if strings.Contains(matter, "save_note") {
		return approved
	}
	return undone("заметка не сохранена инструментом")
}

func retry(t *testing.T, svc *Service, id uuid.UUID) {
	t.Helper()
	raw, _ := json.Marshal(contracts.AgentRequest{CorrelationID: "order:" + id.String(), Kind: models.KindOrder, Context: map[string]any{"chat_id": testChat, "order_id": id.String()}})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
}

const promised = "Запомнил, больше не предложу."

func promises() []openrouter.Message {
	return slices.Repeat([]openrouter.Message{{Content: promised}}, stepsPerAttempt)
}

func TestAnAnswerThatDoesNotDoTheTaskIsNeverSent(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, promises()...)
	llm.judge = noteJudge
	tell(t, svc, "запомни: я не пью кофе")
	settle(t, svc)
	order := core.orders[0]
	if len(core.sent) != 1 || strings.Contains(core.sent[0].Text, promised) || order.Status != models.OrderAnswered || len(llm.asked) != 4 {
		t.Fatalf("sent %+v, asked %d, order %+v", core.sent, len(llm.asked), order)
	}
	if text := core.sent[0].Text; text != "Не вышло: заметка не сохранена инструментом." || !core.sent[0].Permit.Covers(text) {
		t.Errorf("sent %q", text)
	}
}

func TestWhatWasDoneIsNamedWhenTheRestIsNot(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, append([]openrouter.Message{toolCall("save_note", `{"key":"food.coffee","note":"не пьёт кофе"}`)}, promises()...)...)
	llm.judge = func(string) string { return undone("напоминание не создано") }
	tell(t, svc, "запомни: я не пью кофе, и напомни завтра про чай")
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != "Не вышло: напоминание не создано.\n\nСделано: запомнил." {
		t.Fatalf("sent %+v", core.sent)
	}
}

func TestASilentModelIsAdmittedOnceAndTheQuestionIsStillAnswered(t *testing.T) {
	core := &fakeCore{}
	svc, llm, bus := stand(t, core)
	llm.refuse = &openrouter.HTTPError{Status: http.StatusBadGateway}
	tell(t, svc, "сколько я съел?")
	settle(t, svc)
	order := core.orders[0]
	if len(core.sent) != 0 || order.Status != models.OrderOpen || order.Attempts != 1 || order.NextAt == nil || !order.NextAt.Equal(svc.now().Add(time.Minute)) {
		t.Fatalf("a short failure needs no words: sent %+v, order %+v", core.sent, order)
	}
	for range retryAfter {
		retry(t, svc, order.ID)
	}
	if len(core.sent) != 1 || !strings.Contains(core.sent[0].Text, "сейчас не отвечает") || !strings.Contains(core.sent[0].Text, "следующая попытка в 11:03") {
		t.Fatalf("sent %+v", core.sent)
	}
	llm.refuse, llm.answers = nil, []openrouter.Message{{Content: "Сегодня 1200 ккал."}}
	retry(t, svc, order.ID)
	if len(core.sent) != 2 || core.sent[1].Text != "Сегодня 1200 ккал." || core.orders[0].Status != models.OrderAnswered {
		t.Fatalf("sent %+v, order %+v", core.sent, core.orders[0])
	}
	if got := bus.reactions(t); !slices.Equal(got, []string{"✍", "✍", "✍", "✍", "✍", ""}) {
		t.Errorf("reactions %q", got)
	}
}

func TestAnEmptyAccountIsNamedAtOnceAndOnce(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core)
	llm.refuse = &openrouter.HTTPError{Status: http.StatusPaymentRequired}
	tell(t, svc, "сколько я съел?")
	settle(t, svc)
	order := core.orders[0]
	for range retryAfter {
		retry(t, svc, order.ID)
	}
	if len(core.sent) != 1 || core.sent[0].Text != brokeText || core.orders[0].NextAt == nil {
		t.Fatalf("sent %+v, order %+v", core.sent, core.orders[0])
	}
	llm.refuse, llm.answers = nil, []openrouter.Message{{Content: "Сегодня 1200 ккал."}}
	retry(t, svc, order.ID)
	if len(core.sent) != 2 || core.orders[0].Status != models.OrderAnswered {
		t.Fatalf("sent %+v, order %+v", core.sent, core.orders[0])
	}
}

func TestADayWithoutTheModelEndsWithAWord(t *testing.T) {
	core := &fakeCore{}
	svc, llm, bus := stand(t, core)
	llm.refuse = &openrouter.HTTPError{Status: http.StatusBadGateway}
	tell(t, svc, "сколько я съел?")
	settle(t, svc)
	later := svc.now().Add(outageLasts + time.Hour)
	svc.Now = func() time.Time { return later }
	retry(t, svc, core.orders[0].ID)
	if order := core.orders[0]; order.NextAt != nil || len(core.sent) != 1 || core.sent[0].Text != gaveUpText {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	if got := bus.reactions(t); !slices.Equal(got, []string{"✍", "🤷"}) {
		t.Errorf("reactions %q", got)
	}
}

func TestASpentLimitIsWaitedOutUntilTheTimeTheGatewayNamed(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core)
	llm.refuse = &openrouter.HTTPError{Status: http.StatusTooManyRequests, Again: 2*time.Hour + 44*time.Minute}
	tell(t, svc, "сколько я съел?")
	settle(t, svc)
	order := core.orders[0]
	if len(core.sent) != 1 || !strings.Contains(core.sent[0].Text, "следующая попытка в 13:44") || order.Status != models.OrderOpen || order.NextAt == nil || !order.NextAt.Equal(svc.now().Add(2*time.Hour+44*time.Minute+limitSettles)) {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	if end := core.ends[0]; !strings.HasSuffix(end.Result, "Превышен лимит запросов к модели. Следующая попытка в 13:44.") {
		t.Errorf("end %+v", end)
	}
	llm.refuse, llm.answers = nil, []openrouter.Message{{Content: "Сегодня 1200 ккал."}}
	retry(t, svc, order.ID)
	if len(core.sent) != 2 || core.orders[0].Status != models.OrderAnswered {
		t.Fatalf("sent %+v, order %+v", core.sent, core.orders[0])
	}
}

func TestARetryFinishesTheTask(t *testing.T) {
	core := &fakeCore{}
	svc, llm, bus := stand(t, core)
	llm.judge, llm.refuse = noteJudge, &openrouter.HTTPError{Status: http.StatusBadGateway}
	tell(t, svc, "запомни: я не пью кофе")
	settle(t, svc)
	llm.refuse = nil
	llm.answers = []openrouter.Message{toolCall("save_note", `{"key":"food.coffee","note":"не пьёт кофе"}`), {Content: "Запомнил: кофе не предлагаю."}}
	retry(t, svc, core.orders[0].ID)
	order := core.orders[0]
	if len(core.sent) != 1 || core.sent[0].Text != "Запомнил: кофе не предлагаю." || order.Status != models.OrderAnswered || len(order.Calls) != 1 || order.Calls[0].Tool != "save_note" {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	if got := bus.reactions(t); !slices.Equal(got, []string{"✍", ""}) {
		t.Errorf("reactions %q", got)
	}
	retry(t, svc, order.ID)
	if len(core.sent) != 1 || len(core.runs) != 2 {
		t.Errorf("an answered task was taken again: %d sent, %d runs", len(core.sent), len(core.runs))
	}
}

func TestTheJudgeHoldsTheAnswerBack(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Хорошего дня!"}, toolCall("get_journal", `{}`), openrouter.Message{Content: "Данных о сне за сегодня нет: телефон их не прислал."})
	llm.judge = func(matter string) string {
		if strings.Contains(matter, "Хорошего дня!") && !strings.Contains(matter, "Данных о сне за сегодня нет") {
			return undone("нет времени сна")
		}
		return approved
	}
	tell(t, svc, "во сколько я лёг?")
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != "Данных о сне за сегодня нет: телефон их не прислал." {
		t.Fatalf("sent %+v", core.sent)
	}
}

func TestANewMessageIsAnsweredTogetherWithTheUnfinishedOne(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Первый ответ."}, openrouter.Message{Content: "Ответ на оба вопроса."})
	arrived := make(chan struct{})
	once := true
	llm.during = func() {
		if once {
			once = false
			go func() { defer close(arrived); tell(t, svc, "и что завтра?") }()
			for range 200 {
				if svc.lanes.interrupted(testChat) {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Error("the second message did not arrive")
		}
	}
	tell(t, svc, "что сегодня?")
	<-arrived
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != "Ответ на оба вопроса." {
		t.Fatalf("sent %+v", core.sent)
	}
	if len(core.orders) != 2 || core.orders[0].Status != models.OrderDropped || core.orders[1].Status != models.OrderAnswered || !slices.Equal(core.orders[1].Said, []string{"что сегодня?", "и что завтра?"}) {
		t.Errorf("orders %+v", core.orders)
	}
	if len(core.ends) != 2 || core.ends[0].Status != models.RunSkipped || core.ends[1].Status != models.RunDone {
		t.Errorf("ends %+v", core.ends)
	}
}

func TestAnAnswerTheCoreDidNotTakeIsTriedAgain(t *testing.T) {
	core := &fakeCore{deaf: true}
	svc, _, _ := stand(t, core, openrouter.Message{Content: "Сегодня зал."})
	tell(t, svc, "что сегодня?")
	settle(t, svc)
	if order := core.orders[0]; order.Status != models.OrderOpen || order.Attempts != 1 || order.NextAt == nil {
		t.Errorf("order %+v", order)
	}
}

func TestWhatTheToolsFoundInAnEarlierTurnIsKnownInTheNextOne(t *testing.T) {
	at := time.Date(2026, 12, 14, 5, 30, 0, 0, time.UTC)
	meal := models.Order{
		ID: uuid.New(), Status: models.OrderAnswered, Said: []string{"Кремобон 3 штуки"},
		Calls: []models.ToolCall{{
			Tool: "log_meal", Input: `{"items":[{"name":"кремобон"}]}`, At: at,
			Output: `{"answer":"768 ккал","brands":["Кремобон: пирог, упаковка 380 г, штука 64 г, источник https://shop.example/kremobon"]}`,
		}},
	}
	core := &fakeCore{orders: []models.Order{meal}, history: []models.DialogMessage{
		message(models.RoleUser, models.OriginDialog, "Кремобон 3 штуки", at.Add(-time.Minute)),
		message(models.RoleAssistant, models.OriginDialog, "Записал, 768 ккал.", at.Add(time.Minute)),
		message(models.RoleUser, models.OriginDialog, "сколько весит упаковка кремобона", at.Add(20*time.Minute)),
	}}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Упаковка весит 380 г."})
	var judged string
	llm.judge = func(matter string) string {
		judged = matter
		return approved
	}
	tell(t, svc, "сколько весит упаковка кремобона")
	settle(t, svc)
	var replayed openrouter.Message
	for i, m := range llm.asked[0].Messages {
		if m.Role == "tool" {
			replayed = m
			if before := llm.asked[0].Messages[i-1]; len(before.ToolCalls) != 1 || before.ToolCalls[0].Function.Name != "log_meal" || before.ToolCalls[0].ID != m.ToolCallID {
				t.Errorf("the call before its result: %+v", before)
			}
		}
	}
	if !strings.Contains(replayed.Content, "упаковка 380 г") {
		t.Errorf("the model does not see what it found before: %+v", llm.asked[0].Messages)
	}
	if !strings.Contains(judged, "упаковка 380 г") {
		t.Errorf("the judge does not know what was found before:\n%s", judged)
	}
	if len(core.sent) != 1 {
		t.Fatalf("sent %+v", core.sent)
	}
}

func TestAContinuedTaskTakesTheOldWordsAndWork(t *testing.T) {
	older := models.Order{
		ID: uuid.New(), Status: models.OrderOpen, Attempts: 0, Said: []string{"запомни: я не пью кофе"},
		Calls: []models.ToolCall{{Tool: "save_note", Output: "ok", At: time.Date(2026, 12, 14, 5, 59, 0, 0, time.UTC)}},
	}
	core := &fakeCore{orders: []models.Order{older}}
	svc, _, _ := stand(t, core, openrouter.Message{Content: "Запомнил: кофе не предлагаю."})
	tell(t, svc, "ну что?")
	settle(t, svc)
	if core.orders[0].Status != models.OrderDropped || len(core.orders[1].Calls) != 1 || len(core.orders[1].Said) != 2 || len(core.sent) != 1 {
		t.Fatalf("orders %+v, sent %+v", core.orders, core.sent)
	}
}

func TestTheConfirmedRestIsSentInsteadOfEndlessRewriting(t *testing.T) {
	const draft = "Дефицит держится: 1981 из 2030 ккал, белка 102 из 152 г. Квадрицепс закрыт полностью."
	for name, c := range map[string]struct {
		answer string
		want   string
		asked  int
	}{
		"an untrue sentence": {`{"asks":[{"what":"оценка","by":"words","done":true}],"claims":[{"says":"Квадрицепс закрыт полностью","from":"data","ok":false}]}`, "Дефицит держится: 1981 из 2030 ккал, белка 102 из 152 г.", 2},
		"an unmet wish":      {`{"asks":[{"what":"балл","by":"words","done":false}]}`, draft, 3},
		"an unasked change":  {`{"asks":[{"what":"список","by":"words","done":true}],"changes":[{"did":"время записи","asked":"","ok":false}]}`, draft, 3},
	} {
		t.Run(name, func(t *testing.T) {
			core := &fakeCore{}
			svc, llm, _ := stand(t, core, slices.Repeat([]openrouter.Message{{Content: draft}}, stepsPerAttempt)...)
			llm.judge = func(string) string { return c.answer }
			tell(t, svc, "оцени неделю")
			settle(t, svc)
			if len(core.sent) != 1 || core.sent[0].Text != c.want || !core.sent[0].Permit.Covers(c.want) || len(llm.asked) != c.asked {
				t.Fatalf("sent %+v, asked %d", core.sent, len(llm.asked))
			}
		})
	}
}

func TestAWholeDraftIsBetterThanItsTail(t *testing.T) {
	tail := gate.Ruling{Spare: "100 ккал было бы в батончике поменьше.", Kept: 0.4}
	whole := gate.Ruling{Spare: "В нём 250 ккал: 51 г по 490. 100 ккал было бы в батончике поменьше.", Kept: 1, Missing: []string{"убрать предложение"}}
	if better(tail, whole) || !better(whole, tail) {
		t.Error("a tail without the answer is preferred")
	}
}
