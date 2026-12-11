package texts

import (
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func Fallback(kind string, context map[string]any) string {
	switch kind {
	case models.KindDeadlineReminder:
		if text := DeadlineReminder(context); text != "" {
			return text
		}
	case models.KindQuestion:
		if text := Nudge(context); text != "" {
			return text
		}
	}
	return FallbackBodies[kind]
}

func DeadlineReminder(context map[string]any) string {
	title, _ := context["task_title"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return ""
	}
	quoted := "«" + title + "»"
	start, _ := context["start_time"].(string)
	if start == "" {
		date, _ := context["target_date"].(string)
		if d, err := time.Parse("2006-01-02", date); err == nil {
			return fmt.Sprintf("Срок задачи %s — %s. Успеваешь?", quoted, d.Format("02.01"))
		}
		return fmt.Sprintf("У задачи %s подходит срок. Успеваешь?", quoted)
	}
	stage, _ := context["stage"].(string)
	requires, _ := context["requires_pomodoro"].(bool)
	minutes := intValue(context["minutes_until"])
	switch stage {
	case "start":
		return fmt.Sprintf("%s — по плану %s. Запусти помидор.", start, quoted)
	case "no_pomodoro":
		return fmt.Sprintf("%s по плану с %s, прошло %s, а помидор не запущен. Начни с одного помидора.", quoted, start, minutesText(minutes))
	case "resume":
		return fmt.Sprintf("Возвращаемся к задаче %s (по плану с %s). Запусти помидор.", quoted, start)
	}
	if requires {
		return fmt.Sprintf("Через %s, в %s — %s. Приготовься к первому помидору.", minutesText(minutes), start, quoted)
	}
	return fmt.Sprintf("Через %s, в %s — %s.", minutesText(minutes), start, quoted)
}

func intValue(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func minutesText(m int) string {
	if m < 1 {
		m = 1
	}
	if m < 60 {
		return fmt.Sprintf("%d мин", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d ч", m/60)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}
