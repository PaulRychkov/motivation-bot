package transcript

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const opening = "(переписка началась раньше)"

var labelRe = regexp.MustCompile(`^\s*\[(?:\d{2}\.\d{2} )?\d{2}:\d{2}[^\]\n]*\]:?\s*`)

func Label(m models.DialogMessage, loc *time.Location) string {
	parts := []string{m.CreatedAt.In(loc).Format("02.01 15:04"), "#" + m.Ref()}
	switch {
	case m.Role == models.RoleAssistant && m.Origin == models.OriginBackground:
		parts = append(parts, "бот написал сам")
	case m.Role == models.RoleUser && m.Origin == models.OriginButton:
		parts = append(parts, "нажата кнопка")
	case m.Role == models.RoleUser && m.Origin == models.OriginForm:
		parts = append(parts, "заполнена форма")
	}
	if n := len(m.AttachmentIDs()); n > 0 {
		parts = append(parts, fmt.Sprintf("фото: %d", n))
	}
	if m.EditedAt != nil {
		parts = append(parts, "исправлено "+m.EditedAt.In(loc).Format("15:04"))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func Strip(text string) string {
	for {
		next := labelRe.ReplaceAllString(text, "")
		if next == text {
			return strings.TrimSpace(text)
		}
		text = next
	}
}

func visible(m models.DialogMessage) bool {
	if m.DeletedAt != nil || (m.Role != models.RoleUser && m.Role != models.RoleAssistant) {
		return false
	}
	return strings.TrimSpace(m.Text()) != "" || len(m.AttachmentIDs()) > 0
}

func recent(history []models.DialogMessage, limit int) []models.DialogMessage {
	var out []models.DialogMessage
	for _, m := range history {
		if visible(m) {
			out = append(out, m)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func Messages(history []models.DialogMessage, loc *time.Location, limit int) []openrouter.Message {
	var out []openrouter.Message
	for _, m := range recent(history, limit) {
		if len(out) == 0 && m.Role != models.RoleUser {
			out = append(out, openrouter.Message{Role: models.RoleUser, Content: opening})
		}
		out = append(out, openrouter.Message{Role: m.Role, Content: Label(m, loc) + " " + strings.TrimSpace(m.Text())})
	}
	return out
}

func Text(history []models.DialogMessage, loc *time.Location, limit int) string {
	var b strings.Builder
	for _, m := range recent(history, limit) {
		who := "Павел"
		if m.Role == models.RoleAssistant {
			who = "Бот"
		}
		fmt.Fprintf(&b, "%s %s: %s\n", Label(m, loc), who, strings.TrimSpace(m.Text()))
	}
	return b.String()
}
