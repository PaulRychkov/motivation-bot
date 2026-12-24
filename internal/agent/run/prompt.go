package run

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const journalLinesShown = 70

func (s *Service) buildSystemPrompt(p models.ChatProfile, notes []models.AgentNote, created bool) string {
	var b strings.Builder
	b.WriteString(s.Prompts.Get("dialog"))
	b.WriteString("\n\n## Навыки\nНавык — правила и инструменты для одного дела. Прочитай сообщение Павла и сам реши, нужен ли навык. Нужен — открой через open_skill только тот, без которого его просьбу не выполнить. Нужен всегда, когда он просит изменить что-то в плане, записать, посчитать или посоветовать о еде, добавках, теле и тренировках: без навыка у тебя нет ни нужного инструмента, ни источников, а отвечать по памяти нельзя. На разговор, указание, как отвечать, и вопрос, ответ на который уже есть выше, навыки не нужны.\n" + s.Skills.Catalog(nil))
	b.WriteString("\n## Профиль Павла\n")
	fmt.Fprintf(&b, "- Часовой пояс: %s\n", p.Timezone)
	fmt.Fprintf(&b, "- Утренний план: %s, вечерний итог: %s\n", minutesToHHMM(p.MorningPlanMin), minutesToHHMM(p.EveningReviewMin))
	if s.Cfg.DayReportEnabled {
		fmt.Fprintf(&b, "- Отчёт о дне: %s\n", minutesToHHMM(logic.DayReportMinute(p.DayReportMin, s.Cfg.DayReportMin)))
	}
	fmt.Fprintf(&b, "- Тон: %s\n", p.DefaultTone)
	if p.QuietStartMin != nil && p.QuietEndMin != nil {
		fmt.Fprintf(&b, "- Тихие часы: %s–%s\n", minutesToHHMM(*p.QuietStartMin), minutesToHHMM(*p.QuietEndMin))
	}
	if p.PausedUntil != nil {
		fmt.Fprintf(&b, "- Свои сообщения бота на паузе до %s включительно\n", p.PausedUntil.String())
	}
	if p.Persona != nil && *p.Persona != "" {
		b.WriteString("\n## Персона\n" + *p.Persona + "\n")
	}
	b.WriteString(renderNotes(notes))
	if created {
		b.WriteString("\n" + s.Prompts.Get("onboarding"))
	}
	return b.String()
}

func renderNotes(notes []models.AgentNote) string {
	var b strings.Builder
	for _, n := range notes {
		if strings.Contains(n.Key, ":") {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s\n", n.Key, noteText(n))
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## Что ты запомнил о Павле\n" + b.String()
}

func renderJournal(j models.Journal, err error) string {
	if err != nil {
		return "\n## Журнал дня\nСейчас недоступен, возьми его инструментом get_journal.\n"
	}
	lines := strings.Split(strings.TrimRight(tools.JournalText(j), "\n"), "\n")
	note := ""
	if len(lines) > journalLinesShown {
		note = fmt.Sprintf("(показаны последние %d событий, раньше — get_journal)\n", journalLinesShown)
		lines = append(lines[:1:1], lines[len(lines)-journalLinesShown:]...)
	}
	return "\n## Журнал дня\nЧто было на самом деле, события от 5 минут.\n" + note + strings.Join(lines, "\n") + "\n"
}

var weekdaysRU = [...]string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}

func dateContext(now time.Time, today string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Сейчас\n%s, %s (%s). Ближайшие дни:", now.Format("15:04"), weekdaysRU[now.Weekday()], now.Format("2006-01-02"))
	for i := 1; i <= 7; i++ {
		d := now.AddDate(0, 0, i)
		fmt.Fprintf(&b, " %s %s;", weekdaysRU[d.Weekday()], d.Format("2006-01-02"))
	}
	b.WriteString("\n")
	if date := now.Format(isoDay); today != date {
		fmt.Fprintf(&b, "Павел ещё не ложился, поэтому у него продолжается день %s: %s. То, что только будет («сегодня в 8 утра»), — уже %s.\n", today, namedDays(today), date)
	}
	return b.String()
}

const relativeDays = "«Сегодня», «вчера» и «завтра» в сообщении Павла считай от дня, который у него шёл, когда он это писал, а не от текущего времени: пока он не лёг спать, продолжается прежний день, даже после полуночи.\n"

func toldContext(told, now time.Time, today string) string {
	if now.Sub(told) <= answeredLate {
		return relativeDays + fmt.Sprintf("В сообщении, на которое ты отвечаешь, %s. Эти даты передавай в инструменты и пиши в названиях записей.\n", namedDays(today))
	}
	return relativeDays + fmt.Sprintf("Сообщение, на которое ты отвечаешь, Павел написал не сейчас, а %s, %s в %s. В нём %s, «через час» — от %s. Эти даты передавай в инструменты и пиши в названиях записей.\n",
		weekdaysRU[told.Weekday()], told.Format(isoDay), told.Format("15:04"), namedDays(today), told.Format("15:04"))
}

func minutesToHHMM(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func noteText(n models.AgentNote) string {
	var value struct {
		Note string `json:"note"`
	}
	if json.Unmarshal(n.Value, &value) == nil && value.Note != "" {
		return value.Note
	}
	return string(n.Value)
}
