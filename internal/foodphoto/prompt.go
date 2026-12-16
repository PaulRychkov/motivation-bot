package foodphoto

import (
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	strictReminder = "Ответь только одним JSON-объектом по схеме: без текста до и после и без ограждения из обратных кавычек."
	retryNotice    = "Прошлый ответ нельзя было разобрать как JSON."
)

func RenderPrompt(template string, t *portion.Tables) string {
	groups := make([]string, 0, len(t.GroupIDs()))
	for _, g := range t.GroupIDs() {
		groups = append(groups, string(g))
	}
	shapes := make([]string, 0, len(portion.Shapes()))
	for _, s := range portion.Shapes() {
		shapes = append(shapes, string(s))
	}
	states := make([]string, 0, len(portion.States()))
	for _, s := range portion.States() {
		states = append(states, string(s))
	}
	return strings.NewReplacer(
		"{{groups}}", strings.Join(groups, ", "),
		"{{shapes}}", strings.Join(shapes, ", "),
		"{{states}}", strings.Join(states, ", "),
	).Replace(template)
}

func UserText(photos int, caption string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Снимков: %d.", photos)
	if caption = strings.TrimSpace(caption); caption != "" {
		b.WriteString(" Подпись: ")
		b.WriteString(caption)
	}
	return b.String()
}
