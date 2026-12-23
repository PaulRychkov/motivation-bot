package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func coffeeRecord() *models.OpenEstimate {
	return &models.OpenEstimate{
		Record: "r1", Number: "7c41aa02", Date: "2026-12-14", Title: "еда за день", RecordedAt: time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC),
		Kcal: 37, Lines: []models.MealLine{{Name: "капучино", Grams: 93, Kcal: 37, Basis: "как в прошлый раз, 93 г"}},
	}
}

func TestTheGateKnowsThatTheRecordContradictsHisWords(t *testing.T) {
	const why = "он сказал 0.3, в таблице 93 г"
	const gap = "капучино: " + why
	at := time.Date(2026, 12, 14, 5, 45, 0, 0, time.UTC)
	core := &fakeCore{meal: coffeeRecord(), history: []models.DialogMessage{message(models.RoleUser, models.OriginDialog, "Капучино 0.3. Ты врёшь", at)}}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Всё записано верно."}, openrouter.Message{Content: "Капучино исправлен."})
	llm.table = func(matter string) string {
		if !strings.Contains(matter, "Капучино 0.3") || !strings.Contains(matter, "93 г") {
			t.Errorf("the check sees %q", matter)
		}
		return `{"rows":[{"row":1,"wrong":"` + why + `","foreign":false}]}`
	}
	var seen []string
	llm.judge = func(matter string) string {
		seen = append(seen, matter)
		if strings.Contains(matter, "Всё записано верно") {
			return `{"done":false,"missing":"` + gap + `"}`
		}
		return approved
	}
	tell(t, svc, "Капучино 0.3. Ты врёшь")
	settle(t, svc)
	if len(seen) != 2 || !strings.Contains(seen[0], "## Запись расходится с его словами\n- "+gap) {
		t.Fatalf("the judge saw %q", seen)
	}
	if len(core.sent) != 1 || core.sent[0].Text != "Капучино исправлен." {
		t.Errorf("sent %+v", core.sent)
	}
}

func TestAConfirmedRecordIsNotChecked(t *testing.T) {
	core := &fakeCore{meal: coffeeRecord()}
	core.meal.Closed = true
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Привет."})
	llm.table = func(string) string {
		t.Error("a confirmed record was checked")
		return `{"rows":[]}`
	}
	tell(t, svc, "привет")
	settle(t, svc)
	if len(core.sent) != 1 {
		t.Errorf("sent %+v", core.sent)
	}
}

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
