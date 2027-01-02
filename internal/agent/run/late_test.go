package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAnAnswerThatComesLaterStillSeesTheQuestion(t *testing.T) {
	const asked = "Во сколько был зал?"
	at := time.Date(2026, 12, 14, 5, 45, 0, 0, time.UTC)
	core := &fakeCore{history: []models.DialogMessage{
		message(models.RoleUser, models.OriginDialog, asked, at),
		message(models.RoleAssistant, models.OriginBackground, "Работа стоит уже 60 минут", at.Add(time.Minute)),
	}}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Зал был 09:45–10:21."})
	tell(t, svc, asked)
	settle(t, svc)
	msgs := llm.asked[0].Messages
	if last := msgs[len(msgs)-1]; last.Role != models.RoleUser || !strings.HasSuffix(last.Content, asked) {
		t.Errorf("the model answers %q from %s", last.Content, last.Role)
	}
}

func bandKnownUntil(at time.Time) models.DaySnapshot {
	return models.DaySnapshot{BandUntil: &at}
}

func TestAnAnswerWithoutTheDataIsFinishedWhenTheDataCome(t *testing.T) {
	const asked, first, second = "А зал где?", "От браслета данных о тренировке пока нет.", "Про зал: тренировка была 12:58–16:10, браслет передал её только что."
	morning := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	core := &fakeCore{day: bandKnownUntil(morning)}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: first}, openrouter.Message{Content: "НЕ ПИСАТЬ: тренировки в данных по-прежнему нет"}, openrouter.Message{Content: second})
	tell(t, svc, asked)
	settle(t, svc)
	order := core.orders[0]
	if order.Awaits != models.AwaitsBand || order.Status != models.OrderAnswered || len(core.sent) != 1 {
		t.Fatalf("sent %+v, order %+v", core.sent, order)
	}
	reopen := func() {
		core.orders[0].Status = models.OrderOpen
		retry(t, svc, order.ID)
	}
	if reopen(); len(core.sent) != 1 || core.orders[0].Awaits != models.AwaitsBand || core.orders[0].Status != models.OrderAnswered {
		t.Fatalf("nothing new was sent: %+v, order %+v", core.sent, core.orders[0])
	}
	msgs := llm.asked[len(llm.asked)-1].Messages
	if last := msgs[len(msgs)-1]; last.Role != models.RoleUser || !strings.Contains(last.Content, "сна и тренировок с браслета") || !strings.HasSuffix(last.Content, asked) {
		t.Errorf("the model answers %q", last.Content)
	}
	core.day = bandKnownUntil(morning.Add(12 * time.Hour))
	llm.judge = func(matter string) string {
		if !strings.Contains(matter, "поздний ответ") {
			t.Error("the judge does not know the answer is late")
		}
		return approved
	}
	if reopen(); len(core.sent) != 2 || core.sent[1].Text != second || core.orders[0].Awaits != "" {
		t.Errorf("sent %+v, order %+v", core.sent, core.orders[0])
	}
}

func TestASilentModelDoesNotSpoilAnAnswerAlreadyGiven(t *testing.T) {
	core := &fakeCore{day: bandKnownUntil(time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC))}
	svc, _, _ := stand(t, core, openrouter.Message{Content: "Браслет ещё не передал сон."})
	tell(t, svc, "какой был сон?")
	settle(t, svc)
	for range len(retryAfter) + 1 {
		core.orders[0].Status = models.OrderOpen
		retry(t, svc, core.orders[0].ID)
	}
	if len(core.sent) != 1 || core.orders[0].Status != models.OrderAnswered || core.orders[0].NextAt != nil {
		t.Errorf("sent %+v, order %+v", core.sent, core.orders[0])
	}
}

func TestAnAnswerBasedOnFullDataIsNotWaitedFor(t *testing.T) {
	asked := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	fresh, stale := asked.Add(-10*time.Minute), asked.Add(-5*time.Hour)
	for _, c := range []struct {
		answer      string
		band, phone *time.Time
		want        string
	}{
		{"По браслету тренировка была 10:10–11:40.", &fresh, nil, ""},
		{"Браслет ещё не передал тренировку.", &stale, nil, models.AwaitsBand},
		{"Тренировки в данных нет, браслет передавал записи только до 13:02.", &stale, nil, models.AwaitsBand},
		{"По браслету ты спал 03:49–09:55, 6 ч 06 мин.", &stale, nil, ""},
		{"Интернет на телефоне тут ни при чём, экран 3 ч 15 мин.", &fresh, &stale, ""},
		{"Браслет ещё не передал тренировку.", nil, nil, ""},
		{"Капучино — 120 ккал.", &stale, &stale, ""},
		{"Телефон молчит, экран за день неизвестен.", &fresh, &stale, models.AwaitsPhone},
	} {
		if got := (knowledge{told: asked, bandUntil: c.band, phoneUntil: c.phone}).awaited(c.answer); got != c.want {
			t.Errorf("%q awaits %q, want %q", c.answer, got, c.want)
		}
	}
}

func TestARepeatedPhraseIsSentOnce(t *testing.T) {
	const phrase = "Капучино теперь 300 мл, 123 ккал."
	core := &fakeCore{}
	svc, _, _ := stand(t, core, openrouter.Message{Content: phrase + "\n\n" + phrase + "\n\n" + phrase})
	tell(t, svc, "исправь капучино")
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != phrase || !core.sent[0].Permit.Covers(phrase) {
		t.Errorf("sent %+v", core.sent)
	}
}
