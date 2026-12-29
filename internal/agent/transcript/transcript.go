package transcript

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	opening        = "(переписка началась раньше)"
	photoRefLength = 8
	latestWhole    = 16
	olderBotKept   = 240
)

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
	for _, id := range m.AttachmentIDs() {
		parts = append(parts, "фото #"+PhotoRef(id))
	}
	if m.EditedAt != nil {
		parts = append(parts, "исправлено "+m.EditedAt.In(loc).Format("15:04"))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func PhotoRef(id uuid.UUID) string { return id.String()[:photoRefLength] }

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

func line(m models.DialogMessage, loc *time.Location, text string) string {
	who := "Павел"
	if m.Role == models.RoleAssistant {
		who = "Бот"
	}
	return fmt.Sprintf("%s %s: %s\n", Label(m, loc), who, text)
}

func Text(history []models.DialogMessage, loc *time.Location, limit int) string {
	var b strings.Builder
	for _, m := range recent(history, limit) {
		b.WriteString(line(m, loc, strings.TrimSpace(m.Text())))
	}
	return b.String()
}

func ForCheck(history []models.DialogMessage, loc *time.Location) string {
	shown := windowed(history)
	var b strings.Builder
	if len(shown) < len(recent(history, 0)) {
		b.WriteString(opening + "\n")
	}
	for i, m := range shown {
		text := strings.TrimSpace(m.Text())
		if m.Role == models.RoleAssistant && i < len(shown)-latestWhole {
			text = clip(text, olderBotKept)
		}
		b.WriteString(line(m, loc, text))
	}
	return b.String()
}
