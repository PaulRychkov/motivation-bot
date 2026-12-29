package run

import (
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestLatelyKeepsTheWordsOfTheSameTalk(t *testing.T) {
	told := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	say := func(role, text string, before time.Duration) models.DialogMessage {
		return models.DialogMessage{Role: role, Content: &text, CreatedAt: told.Add(-before)}
	}
	history := []models.DialogMessage{
		say(models.RoleUser, "утром бегал 5 км", 6*time.Hour),
		say(models.RoleUser, "грудь 40 на 15", 40*time.Minute),
		say(models.RoleAssistant, "Записать?", 39*time.Minute),
		say(models.RoleUser, "и 50 на 8", 20*time.Minute),
		say(models.RoleUser, "ну так запиши", 0),
	}
	if got, want := saidLately(history, models.Order{Said: []string{"ну так запиши"}}, told), "грудь 40 на 15\nи 50 на 8"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
