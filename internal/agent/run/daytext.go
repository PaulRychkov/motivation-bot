package run

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

var statusText = map[string]string{
	"completed":   "выполнено",
	"skipped":     "пропущено",
	"missed":      "пропущено по сроку",
	"rescheduled": "перенесено",
}

const onlyPomodoros = "Это счёт одних помидоров: сколько он всего работал и отвлекался за день — get_day_report."

var recurrenceText = map[string]string{
	"daily":             "ежедневная",
	"weekdays":          "по будням",
	"weekly":            "еженедельная",
	"once":              "разовая",
	"spaced_repetition": "интервальное повторение",
}

func renderDayForMessage(day models.DaySnapshot, ok bool) string {
	text := slotNumber.ReplaceAllString(strings.ReplaceAll(renderDay(day, ok), numberedSlots, unnumberedSlots), "- ")
	if ok {
		text += pomodoroTotal(day.Pomodoro, day.Now)
	}
	return text
}

const (
	totalLine  = "\nСтрока о помидорах для плана на день: «Всего %s%s.»\n"
	restIsLate = " из %d, остальные сегодня уже не влезают"
	firstAhead = ", первый — «%s» в %s"
	firstIsOn  = ", первый — «%s», прямо сейчас"
)

func pomodoroTotal(p *models.PomodoroSummary, now string) string {
	if p == nil || p.PlanLost || p.Total <= p.Done {
		return ""
	}
	total := texts.Count(p.Total, "помидор", "помидора", "помидоров")
	if p.Planned > p.Total {
		total += fmt.Sprintf(restIsLate, p.Planned)
	}
	first := ""
	for _, sl := range p.Slots {
		if sl.Done || sl.Overflow || sl.Start == "" || sl.End <= now {
			continue
		}
		if first = fmt.Sprintf(firstAhead, sl.Title, sl.Start); sl.Start <= now {
			first = fmt.Sprintf(firstIsOn, sl.Title)
		}
		break
	}
	return fmt.Sprintf(totalLine, total, first)
}

func renderDay(day models.DaySnapshot, ok bool) string {
	var b strings.Builder
	b.WriteString("\n## Сегодня\n")
	if !ok {
		b.WriteString("Снимок дня сейчас недоступен — если нужны задачи или помидоры, возьми их инструментами tasks_* и pomodoro_*.\n")
		return b.String()
	}
	b.WriteString(fmt.Sprintf("Дата %s, сейчас %s. Это актуальные данные из tasks и pomodoro — опирайся на них, а не на догадки.\n", day.Date, day.Now))

	var timed, effort []models.DayTask
	for _, t := range day.Tasks {
		if t.Kind == models.DayTaskEffort {
			effort = append(effort, t)
		} else {
			timed = append(timed, t)
		}
	}
	if len(timed) > 0 {
		b.WriteString("\nПо времени:\n")
		for _, t := range timed {
			span := t.Start
			if t.End != "" {
				span += "–" + t.End
			}
			kind := "событие без помидоров: помидоры не предлагать, не переносится"
			if t.Kind == models.DayTaskWindow {
				kind = "рабочее окно: часть помидоров внутри отдана этой задаче"
			}
			b.WriteString(fmt.Sprintf("- %s %s — %s%s%s\n", span, t.Title, kind, dayOnly(t), statusSuffix(t.Status)))
		}
	}
	if len(effort) > 0 {
		b.WriteString("\nЗадачи на объём:\n")
		for _, t := range effort {
			b.WriteString(fmt.Sprintf("- %s — %s; %s; %s%s%s\n", t.Title, effortText(t), recurrenceLabel(t.Recurrence), moveText(t), dayOnly(t), statusSuffix(t.Status)))
		}
	}
	if p := day.Pomodoro; p != nil && p.PlanLost {
		b.WriteString(fmt.Sprintf("\nПомидоры: за сегодня засчитано %s. План помидоров сейчас недоступен (приложение помидора на ноутбуке не на связи).\n", strconv.FormatFloat(p.Credit, 'f', -1, 64)))
	} else if p != nil {
		b.WriteString(fmt.Sprintf("\nПомидоры: пройдено %d из %d слотов плана, засчитано %s", p.Done, p.Total, strconv.FormatFloat(p.Credit, 'f', -1, 64)))
		if p.Planned > p.Total {
			b.WriteString(fmt.Sprintf(", а с начала дня по плану было %d: остальные вышли за окно плана помидоров. Это окно расписания, а не его сон: помидор, запущенный позже, тоже засчитается", p.Planned))
		} else if p.Overflow > 0 {
			b.WriteString(fmt.Sprintf(", сверх плана ещё %d", p.Overflow))
		}
		if p.Phase != "" && p.Phase != "idle" {
			b.WriteString(", таймер сейчас идёт")
		}
		b.WriteString(". " + onlyPomodoros + "\n")
		if len(p.ByTask) > 0 {
			parts := make([]string, 0, len(p.ByTask))
			for _, s := range p.ByTask {
				parts = append(parts, fmt.Sprintf("%s %d (сделано %d)", s.Title, s.Slots, s.Done))
			}
			b.WriteString("Слоты по задачам: " + strings.Join(parts, ", ") + ".\n")
		}
		if len(p.Slots) > 0 {
			b.WriteString(numberedSlots)
			for _, sl := range p.Slots {
				b.WriteString(slotLine(sl))
			}
		}
	} else {
		b.WriteString("\nПлан помидоров сейчас недоступен (приложение помидора на ноутбуке не на связи).\n")
	}
	writeList(&b, "\nЧто было на самом деле (сон, тренировки, фактическое время событий):\n", day.Facts)
	writeList(&b, "\nОткуда есть данные:\n", day.DataStatus)
	if day.MutedUntil != "" {
		b.WriteString("\nНапоминания о работе отключены до " + day.MutedUntil + " по просьбе пользователя.\n")
	}
	return b.String()
}

func dayOnly(t models.DayTask) string {
	if t.Replaces == "" {
		return ""
	}
	return "; изменено только на этот день, по обычному правилу в другие дни"
}

func writeList(b *strings.Builder, header string, lines []string) {
	if len(lines) == 0 {
		return
	}
	b.WriteString(header)
	for _, line := range lines {
		b.WriteString("- " + line + "\n")
	}
}

func effortText(t models.DayTask) string {
	if t.EffortMinutes <= 0 {
		return fmt.Sprintf("сделано %d мин", t.ProgressMinutes)
	}
	return fmt.Sprintf("сделано %d из %d мин", t.ProgressMinutes, t.EffortMinutes)
}

func recurrenceLabel(kind string) string {
	if text, ok := recurrenceText[kind]; ok {
		return text
	}
	if kind == "" {
		return "без повторения"
	}
	return kind
}

func moveText(t models.DayTask) string {
	if t.Reschedulable {
		return "можно перенести"
	}
	return "не переносится (завтра будет новое вхождение само)"
}

func statusSuffix(status string) string {
	if text, ok := statusText[status]; ok {
		return " — " + text
	}
	return ""
}

const (
	numberedSlots   = "\nСлоты плана помидоров (номер — для pomodoro_start и pomodoro_set_slot):\n"
	unnumberedSlots = "\nПомидоры по плану (называй дело и время):\n"
)

var slotNumber = regexp.MustCompile(`(?m)^- #\d+ `)

func slotLine(sl models.PlanSlot) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("- #%d", sl.Idx+1))
	switch {
	case sl.Start != "" && sl.End != "":
		b.WriteString(" " + sl.Start + "–" + sl.End)
	case sl.Start != "":
		b.WriteString(" " + sl.Start)
	}
	b.WriteString(" " + sl.Title)
	if sl.FocusMinutes > 0 {
		b.WriteString(fmt.Sprintf(", %d мин", sl.FocusMinutes))
	}
	if sl.Window != "" {
		b.WriteString(", в окне «" + sl.Window + "»")
	}
	var marks []string
	switch {
	case sl.Done:
		marks = append(marks, "сделан")
	case sl.State == "running":
		marks = append(marks, "идёт сейчас")
	case sl.State == "paused":
		marks = append(marks, "на паузе")
	case sl.State == "stopped":
		marks = append(marks, "остановлен без зачёта")
	}
	if sl.Pinned {
		marks = append(marks, "закреплён вручную")
	}
	if sl.Overflow {
		marks = append(marks, "не влез в день")
	}
	if len(marks) > 0 {
		b.WriteString(" — " + strings.Join(marks, ", "))
	}
	b.WriteString("\n")
	return b.String()
}
