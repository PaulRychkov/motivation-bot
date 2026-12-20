package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func saidAt(role string, at time.Time, text string) models.DialogMessage {
	return models.DialogMessage{Role: role, Content: &text, CreatedAt: at}
}

func TestTheTopicOutlivesThreeShortMessages(t *testing.T) {
	now := time.Date(2026, 12, 15, 22, 44, 0, 0, time.UTC)
	before := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	history := []models.DialogMessage{
		saidAt(models.RoleUser, before(90), "пойду в зал"),
		saidAt(models.RoleUser, before(28), "съел гречку с курицей"),
		saidAt(models.RoleAssistant, before(27), "2640 ккал"),
		saidAt(models.RoleUser, before(20), "меньше"),
		saidAt(models.RoleUser, before(10), "ещё"),
		saidAt(models.RoleUser, before(5), "34"),
		saidAt(models.RoleAssistant, before(4), "Записать тренировку?"),
		saidAt(models.RoleUser, now, "меньше"),
	}
	heard := listen(now, "меньше", history)
	about := strings.Join(heard.about(""), "|")
	if !strings.Contains(about, "гречку") || strings.Contains(about, "зал") {
		t.Fatalf("the topic is %q", about)
	}
	if !strings.Contains(strings.Join(heard.spoken(""), "|"), "тренировку?") {
		t.Fatal("an answer to a question of the bot is about the same thing")
	}
	history[6] = saidAt(models.RoleAssistant, before(4), "Завтра тренировка в 7.")
	if strings.Contains(strings.Join(listen(now, "меньше", history).spoken(""), "|"), "тренировка") {
		t.Fatal("a remark of the bot is not a word of the user")
	}
}
