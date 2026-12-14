package transcript

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var zone = time.FixedZone("UTC+5", 5*3600)

func said(role, origin, text string, at string) models.DialogMessage {
	when, err := time.ParseInLocation("2006-01-02 15:04", at, zone)
	if err != nil {
		panic(err)
	}
	return models.DialogMessage{
		ID: uuid.MustParse("1a2b3c4d-0000-4000-8000-000000000000"), Role: role, Origin: origin, Content: &text, CreatedAt: when.UTC(),
	}
}

func TestEveryMessageCarriesItsTimeAndNumber(t *testing.T) {
	deleted := said(models.RoleAssistant, models.OriginBackground, "лишнее", "2026-12-14 10:40")
	gone := deleted.CreatedAt
	deleted.DeletedAt = &gone
	edited := said(models.RoleAssistant, models.OriginDialog, "Зал был 09:45–10:21.", "2026-12-14 10:50")
	fixed := edited.CreatedAt.Add(5 * time.Minute)
	edited.EditedAt = &fixed
	photo := said(models.RoleUser, models.OriginDialog, "", "2026-12-14 13:10")
	photo.Attachments = datatypes.JSON(`["1a2b3c4d-0000-4000-8000-000000000001"]`)
	calls := models.DialogMessage{Role: models.RoleAssistant, ToolCalls: datatypes.JSON(`[{}]`)}

	got := Messages([]models.DialogMessage{
		said(models.RoleAssistant, models.OriginBackground, "Доброе утро", "2026-12-14 08:00"),
		calls,
		said(models.RoleTool, models.OriginDialog, "{}", "2026-12-14 08:01"),
		deleted,
		said(models.RoleUser, models.OriginDialog, "Сейчас работа стартанула", "2026-12-14 10:45"),
		edited,
		said(models.RoleUser, models.OriginButton, "Да", "2026-12-14 12:00"),
		photo,
	}, zone, 30)
	want := []string{
		"user " + opening,
		"assistant [14.12 08:00 #1a2b3c4d бот написал сам] Доброе утро",
		"user [14.12 10:45 #1a2b3c4d] Сейчас работа стартанула",
		"assistant [14.12 10:50 #1a2b3c4d исправлено 10:55] Зал был 09:45–10:21.",
		"user [14.12 12:00 #1a2b3c4d нажата кнопка] Да",
		"user [14.12 13:10 #1a2b3c4d фото: 1] ",
	}
	if len(got) != len(want) {
		t.Fatalf("%d messages, want %d: %+v", len(got), len(want), got)
	}
	for i, m := range got {
		if line := m.Role + " " + m.Content; line != want[i] {
			t.Errorf("%d: %q, want %q", i, line, want[i])
		}
	}
}

func TestOnlyTheRecentMessagesStay(t *testing.T) {
	var history []models.DialogMessage
	for i := 0; i < 50; i++ {
		history = append(history, said(models.RoleUser, models.OriginDialog, "в", "2026-12-14 10:00"), said(models.RoleAssistant, models.OriginDialog, "о", "2026-12-14 10:00"))
	}
	if got := Messages(history, zone, 30); len(got) != 30 || got[0].Role != models.RoleUser {
		t.Fatalf("%d messages, the first is %s", len(got), got[0].Role)
	}
}

func TestTheModelMayNotRepeatTheLabel(t *testing.T) {
	for in, want := range map[string]string{
		"[14.12 10:45 #1a2b3c4d] Записал.":                              "Записал.",
		"[14.12 10:45 #1a2b3c4d бот написал сам]: [14.12 10:46] Готово": "Готово",
		"[важно] остаётся":                                              "[важно] остаётся",
	} {
		if got := Strip(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if text := Text([]models.DialogMessage{said(models.RoleUser, "", "Да", "2026-12-14 10:45")}, zone, 5); !strings.Contains(text, "[14.12 10:45 #1a2b3c4d] Павел: Да") {
		t.Errorf("transcript: %q", text)
	}
}
