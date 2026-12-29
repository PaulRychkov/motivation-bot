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

	got := Conversation([]models.DialogMessage{
		said(models.RoleAssistant, models.OriginBackground, "Доброе утро", "2026-12-14 08:00"),
		calls,
		said(models.RoleTool, models.OriginDialog, "{}", "2026-12-14 08:01"),
		deleted,
		said(models.RoleUser, models.OriginDialog, "Сейчас работа стартанула", "2026-12-14 10:45"),
		edited,
		said(models.RoleUser, models.OriginButton, "Да", "2026-12-14 12:00"),
		photo,
	}, nil, models.Order{}, zone)
	want := []string{
		"user " + opening,
		"assistant [14.12 08:00 #1a2b3c4d бот написал сам] Доброе утро",
		"user [14.12 10:45 #1a2b3c4d] Сейчас работа стартанула",
		"assistant [14.12 10:50 #1a2b3c4d исправлено 10:55] Зал был 09:45–10:21.",
		"user [14.12 12:00 #1a2b3c4d нажата кнопка] Да",
		"user [14.12 13:10 #1a2b3c4d фото #1a2b3c4d] ",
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

func TestTheWindowMovesInStepsSoThatThePromptStaysTheSame(t *testing.T) {
	var history []models.DialogMessage
	first := map[string]bool{}
	for i := range 90 {
		m := said(models.RoleUser, models.OriginDialog, "слова", "2026-12-14 10:00")
		m.ID[0], m.CreatedAt = byte(i), m.CreatedAt.Add(time.Duration(i)*time.Minute)
		history = append(history, m)
		if i < 60 {
			continue
		}
		got := Conversation(history, nil, models.Order{}, zone)
		if len(got) < windowLeast || len(got) > windowMost {
			t.Fatalf("%d messages after %d", len(got), i)
		}
		first[got[0].Content] = true
	}
	if len(first) > 6 {
		t.Errorf("the window started at %d different places in 30 messages", len(first))
	}
}

func TestToolCallsStandBetweenTheMessagesInTheirOrder(t *testing.T) {
	asked, answered := said(models.RoleUser, "", "съел рис", "2026-12-14 10:00"), said(models.RoleAssistant, "", "Записал", "2026-12-14 10:02")
	again := said(models.RoleUser, "", "риса было больше", "2026-12-14 10:05")
	past := models.Order{ID: uuid.New(), Calls: []models.ToolCall{{Tool: "log_meal", Input: `{"items":[]}`, Output: strings.Repeat("я", callKept+10), At: asked.CreatedAt.Add(time.Minute)}}}
	current := models.Order{ID: uuid.New(), Calls: []models.ToolCall{{Tool: "edit_meal", Input: "не JSON", Output: "записи нет", Failed: true, At: again.CreatedAt.Add(time.Second)}}}
	got := Conversation([]models.DialogMessage{asked, answered, again}, []models.Order{current, past}, current, zone)
	var roles []string
	for _, m := range got {
		roles = append(roles, m.Role)
	}
	if strings.Join(roles, " ") != "user assistant tool assistant user assistant tool" {
		t.Fatalf("%v", roles)
	}
	if got[1].ToolCalls[0].Function.Name != "log_meal" || got[2].ToolCallID != got[1].ToolCalls[0].ID || len([]rune(got[2].Content)) != callKept+1 {
		t.Errorf("the past call: %+v", got[1:3])
	}
	if got[5].ToolCalls[0].Function.Arguments != `{"text":"не JSON"}` || got[6].Content != failedPrefix+"записи нет" {
		t.Errorf("the failed call: %+v", got[5:])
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

func TestTheCheckSeesHisEarlierWordsWholeAndOldBotRepliesClipped(t *testing.T) {
	long := strings.Repeat("слово ", 100)
	history := []models.DialogMessage{
		said(models.RoleUser, models.OriginDialog, "Сейчас работа стартанула "+long, "2026-12-14 10:45"),
		said(models.RoleAssistant, models.OriginDialog, long, "2026-12-14 10:46"),
	}
	for range latestWhole {
		history = append(history, said(models.RoleAssistant, models.OriginDialog, long, "2026-12-14 10:47"))
	}
	lines := strings.Split(strings.TrimSpace(ForCheck(history, zone)), "\n")
	if len(lines) != len(history) || !strings.HasSuffix(lines[0], strings.TrimSpace(long)) || !strings.Contains(lines[0], "Сейчас работа стартанула") {
		t.Fatalf("%d lines, the first %q", len(lines), lines[0])
	}
	if !strings.HasSuffix(lines[1], "…") || len([]rune(lines[1])) > olderBotKept+60 {
		t.Fatalf("an old reply of the bot is clipped: %q", lines[1])
	}
	if last := lines[len(lines)-1]; strings.HasSuffix(last, "…") {
		t.Fatalf("the latest replies stay whole: %q", last)
	}
	for range windowMost {
		history = append(history, said(models.RoleUser, models.OriginDialog, "ещё", "2026-12-14 10:48"))
	}
	if !strings.HasPrefix(ForCheck(history, zone), opening) {
		t.Fatal("the check knows that the talk began earlier")
	}
}
