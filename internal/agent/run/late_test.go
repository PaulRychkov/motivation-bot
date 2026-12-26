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
