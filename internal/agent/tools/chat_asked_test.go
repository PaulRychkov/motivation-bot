package tools

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestTheQuestionBeingAnsweredIsNotFoundInTheChat(t *testing.T) {
	say := func(role, text string) models.DialogMessage { return models.DialogMessage{Role: role, Content: &text} }
	past := []models.DialogMessage{say(models.RoleUser, "ипотека отменяется"), say(models.RoleAssistant, "понял")}
	asked := []string{"я говорил про ипотеку?\nнайди"}
	all := append(past[:2:2], say(models.RoleUser, "я говорил про ипотеку?"), say(models.RoleUser, "найди"))
	if got := beforeAsked(all, asked); len(got) != 2 {
		t.Fatalf("the question itself stays in: %d", len(got))
	}
	if got := beforeAsked(past[:1], asked); len(got) != 1 {
		t.Fatalf("an earlier message is kept: %d", len(got))
	}
	if got := beforeAsked(all, nil); len(got) != 4 {
		t.Fatalf("without a question nothing is left out: %d", len(got))
	}
}
