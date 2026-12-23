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

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func noteJudge(matter string) string {
	if strings.Contains(matter, "save_note") {
		return approved
	}
	return `{"done":false,"missing":"Не сделано: заметка не сохранена инструментом."}`
}

func retry(t *testing.T, svc *Service, id uuid.UUID) {
	t.Helper()
	raw, _ := json.Marshal(contracts.AgentRequest{CorrelationID: "order:" + id.String(), Kind: models.KindOrder, Context: map[string]any{"chat_id": testChat, "order_id": id.String()}})
	if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
}

func refusals() []openrouter.Message {
	return slices.Repeat([]openrouter.Message{{Content: "Запомнил, больше не предложу."}}, stepsPerAttempt+1)
}

func TestAnAnswerThatDoesNotDoTheTaskIsNeverSent(t *testing.T) {
	core := &fakeCore{}
	svc, llm, bus := stand(t, core, refusals()...)
	llm.judge = noteJudge
	tell(t, svc, "запомни: я не пью кофе")
	settle(t, svc)

	order := core.orders[0]
	if len(core.sent) != 0 || len(llm.asked) != stepsPerAttempt+1 || order.Status != models.OrderOpen || order.Attempts != 1 || order.NextAt == nil || !order.NextAt.Equal(svc.now().Add(time.Minute)) {
		t.Fatalf("sent %+v, asked %d, order %+v", core.sent, len(llm.asked), order)
	}
	if end := core.ends[0]; end.Status != models.RunFailed || !strings.HasPrefix(end.Result, "Ответ не отправлен: Не сделано: заметка не сохранена") || !strings.HasSuffix(end.Result, "Следующая попытка в 11:01.") {
		t.Errorf("end %+v", end)
	}

	for range retryAfter {
		llm.answers = refusals()
		retry(t, svc, order.ID)
	}
	order = core.orders[0]
	if len(core.sent) != 0 || order.Status != models.OrderOpen || order.Attempts != len(retryAfter)+1 || order.NextAt != nil {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	if got := bus.reactions(t); !slices.Equal(got, []string{"✍", "✍", "✍", "✍", "🤷"}) {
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
	if len(core.sent) != 0 || order.Status != models.OrderOpen || order.NextAt == nil || !order.NextAt.Equal(svc.now().Add(2*time.Hour+44*time.Minute+limitSettles)) {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	if end := core.ends[0]; !strings.HasSuffix(end.Result, "Превышен лимит запросов к модели. Следующая попытка в 13:44.") {
		t.Errorf("end %+v", end)
	}
	llm.refuse, llm.answers = nil, []openrouter.Message{{Content: "Сегодня 1200 ккал."}}
	retry(t, svc, order.ID)
	if len(core.sent) != 1 || core.orders[0].Status != models.OrderAnswered {
		t.Fatalf("sent %+v, order %+v", core.sent, core.orders[0])
	}
}

func TestARetryFinishesTheTask(t *testing.T) {
	core := &fakeCore{}
	svc, llm, bus := stand(t, core, refusals()...)
	llm.judge = noteJudge
	tell(t, svc, "запомни: я не пью кофе")
	settle(t, svc)
	llm.answers = []openrouter.Message{toolCall("save_note", `{"key":"food.coffee","note":"не пьёт кофе"}`), {Content: "Запомнил: кофе не предлагаю."}}
	retry(t, svc, core.orders[0].ID)
	order := core.orders[0]
	if len(core.sent) != 1 || core.sent[0].Text != "Запомнил: кофе не предлагаю." || order.Status != models.OrderAnswered || len(order.Effects) != 1 || order.Effects[0].Tool != "save_note" {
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
			return `{"done":false,"missing":"нет времени сна"}`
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
	meal := models.Order{
		ID: uuid.New(), Status: models.OrderAnswered, Said: []string{"Кремобон 3 штуки"},
		Effects: []models.OrderEffect{{
			Tool: "log_meal", At: time.Date(2026, 12, 17, 5, 30, 0, 0, time.UTC),
			Output: `{"answer":"768 ккал","brands":["Кремобон: пирог, упаковка 380 г, штука 64 г, источник https://shop.example/kremobon"]}`,
		}},
	}
	core := &fakeCore{orders: []models.Order{meal}}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Упаковка весит 380 г."})
	var judged string
	llm.judge = func(matter string) string {
		judged = matter
		return approved
	}
	tell(t, svc, "сколько весит упаковка кремобона")
	settle(t, svc)
	system := llm.asked[0].Messages[0].Content
	for name, text := range map[string]string{"prompt": system, "judge": judged} {
		if !strings.Contains(text, "упаковка 380 г") || !strings.Contains(text, "на слова «Кремобон 3 штуки»") {
			t.Errorf("the %s does not know what was found before:\n%s", name, text)
		}
	}
	if len(core.sent) != 1 {
		t.Fatalf("sent %+v", core.sent)
	}
}

func TestAContinuedTaskTakesTheOldWordsAndWork(t *testing.T) {
	older := models.Order{
		ID: uuid.New(), Status: models.OrderOpen, Attempts: 0, Said: []string{"запомни: я не пью кофе"},
		Effects: []models.OrderEffect{{Tool: "save_note", Output: "ok"}},
	}
	core := &fakeCore{orders: []models.Order{older}}
	svc, _, _ := stand(t, core, openrouter.Message{Content: "Запомнил: кофе не предлагаю."})
	tell(t, svc, "ну что?")
	settle(t, svc)
	if core.orders[0].Status != models.OrderDropped || len(core.orders[1].Effects) != 1 || len(core.orders[1].Said) != 2 || len(core.sent) != 1 {
		t.Fatalf("orders %+v, sent %+v", core.orders, core.sent)
	}
}
