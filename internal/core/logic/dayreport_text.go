package logic

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	TelegramTextLimit = 3900
	maxLabelRunes     = 32
	maxWorkNames      = 4
	worthNamingAway   = 60
	worthNaming       = 5
)

type DayReportView struct {
	Report  DayReport `json:"report"`
	Message string    `json:"message"`
}

func DurationText(minutes int) string {
	if minutes < 0 {
		minutes = 0
	}
	if minutes < 60 {
		return strconv.Itoa(minutes) + " мин"
	}
	if minutes%60 == 0 {
		return strconv.Itoa(minutes/60) + " ч"
	}
	return fmt.Sprintf("%d ч %02d мин", minutes/60, minutes%60)
}

func decimalText(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1)
}

func shorten(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}

func reportDateText(date string) string {
	parts := strings.Split(date, "-")
	if len(parts) != 3 {
		return date
	}
	return parts[2] + "." + parts[1]
}

func RenderDayReport(r DayReport) string {
	blocks := []string{reportTitle(r)}
	if r.Review.Headline != "" {
		blocks[0] += "\n" + r.Review.Headline + "."
	}
	blocks = append(blocks,
		strings.Join(factLines(r), "\n"),
		bulletBlock("Хорошо", r.Review.Good),
		bulletBlock("Плохо", r.Review.Bad),
	)
	if r.Review.Tomorrow != "" {
		blocks = append(blocks, "Завтра: "+r.Review.Tomorrow+".")
	}
	blocks = append(blocks, blindText(r.Blind))
	kept := blocks[:0]
	for _, b := range blocks {
		if b != "" {
			kept = append(kept, b)
		}
	}
	return truncateLines(strings.Join(kept, "\n\n"), TelegramTextLimit)
}

func reportTitle(r DayReport) string {
	title := "Итог дня, " + r.Weekday + " " + reportDateText(r.Date)
	switch {
	case !r.measured && !r.PhoneMeasured:
		return title + ": данных почти нет"
	case !r.measured:
		return title + ": ноутбук не виден, оценки нет"
	}
	title += ": " + DurationText(r.ProductiveMinutes) + " полезного времени из " + DurationText(r.TargetMinutes)
	if r.Score == nil {
		return title + ", без оценки"
	}
	return title + ", оценка " + strings.TrimSuffix(decimalText(*r.Score), ",0") + " из 10"
}

func pomodoroText(plan PlanStats) string {
	done := "Помидоры " + strings.Replace(strconv.FormatFloat(plan.PomodoroCredit, 'f', -1, 64), ".", ",", 1)
	switch {
	case plan.PomodoroTotal > 0:
		return done + " из " + strconv.Itoa(plan.PomodoroTotal)
	case plan.PomodoroCredit > 0:
		return done
	}
	return ""
}

func factLines(r DayReport) []string {
	var out []string
	add := func(line string) {
		if line != "" {
			out = append(out, line)
		}
	}
	add(sleepText(r))
	add(workText(r))
	told := r.Review.told
	if f := r.LongestFocus; f.Minutes > 0 && !told[tellFocus] {
		add("Самый длинный фокус " + DurationText(f.Minutes) + ", " + f.From + "–" + f.To)
	}
	add(pomodoroText(r.Plan))
	add(effortsText(r.Efforts, told[tellTasks]))
	if !told[tellWorkout] {
		add(workoutsText(r.Workouts))
	}
	if r.PhoneMeasured && r.DistractionMinutes > 0 && !told[tellDistraction] {
		add(distractionText(r))
	}
	if r.AwayMinutes >= worthNamingAway {
		add("Не за экраном " + DurationText(r.AwayMinutes))
	}
	add(studyText(r.Study))
	add(foodText(r.Food))
	return out
}

func sleepText(r DayReport) string {
	if r.Sleep == nil {
		if r.Wake != "" && r.WakeSource == WakeByActivity && !r.Review.told[tellRise] {
			return "Первая активность в " + r.Wake
		}
		return ""
	}
	return nightText(*r.Sleep)
}

func nightText(s SleepLine) string {
	line := fmt.Sprintf("Сон %s–%s, %s", s.From, s.To, DurationText(s.Minutes))
	if s.DeepMinutes > 0 {
		line += ", глубокий " + DurationText(s.DeepMinutes)
	}
	return line
}

func workText(r DayReport) string {
	if r.WorkFrom == "" {
		return ""
	}
	var names []string
	for _, a := range r.Activities {
		if a.Class == ClassProductive && a.Minutes >= worthNaming && len(names) < maxWorkNames {
			names = append(names, shorten(a.Name, maxLabelRunes)+" "+DurationText(a.Minutes))
		}
	}
	line := "Полезное время с " + r.WorkFrom + " до " + r.WorkTo
	if len(names) > 0 {
		line += ": " + strings.Join(names, ", ")
	}
	return line
}

func effortsText(efforts []EffortLine, untouchedTold bool) string {
	parts := make([]string, 0, len(efforts))
	for _, e := range efforts {
		switch {
		case untouchedTold && e.untouched():
		case e.Closed:
			parts = append(parts, e.Title+" ✓")
		case e.Goal > 0:
			parts = append(parts, fmt.Sprintf("%s %d из %d мин", e.Title, e.Done, e.Goal))
		default:
			parts = append(parts, e.Title+" "+DurationText(e.Done))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Задачи: " + strings.Join(parts, ", ")
}

func workoutsText(ws []WorkoutLine) string {
	if len(ws) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ws))
	for _, w := range ws {
		parts = append(parts, fmt.Sprintf("%s %s–%s, %s", w.Title, w.From, w.To, DurationText(w.Minutes)))
	}
	return "Тренировка: " + strings.Join(parts, "; ")
}

func studyText(s *StudyLine) string {
	if s == nil || s.WeekGoal <= 0 {
		return ""
	}
	if s.Minutes == 0 && s.Answers == 0 {
		if s.WeekDays >= s.WeekGoal {
			return ""
		}
		return "Учёба: сегодня не было, " + weekText(*s)
	}
	parts := make([]string, 0, len(s.Lessons)+2)
	for _, lesson := range s.Lessons {
		parts = append(parts, "урок «"+shorten(lesson, maxLabelRunes)+"»")
	}
	if s.Answers > 0 {
		parts = append(parts, texts.Count(s.Answers, "ответ", "ответа", "ответов"))
	}
	return "Учёба " + DurationText(max(s.Minutes, 1)) + ": " + strings.Join(append(parts, weekText(*s)), ", ")
}

func weekText(s StudyLine) string {
	line := "на этой неделе " + texts.Count(s.WeekDays, "день", "дня", "дней") + " из " + strconv.Itoa(s.WeekGoal)
	if s.WeekStreak > 1 {
		line += ", недель подряд " + strconv.Itoa(s.WeekStreak)
	}
	return line
}

func foodText(f *FoodLine) string {
	if f == nil || f.Meals == 0 {
		return ""
	}
	line := "Еда: " + strconv.Itoa(f.Kcal)
	if f.KcalGoal > 0 {
		line += " из " + strconv.Itoa(f.KcalGoal)
	}
	line += " ккал, белок " + strconv.Itoa(f.Protein)
	if f.ProteinGoal > 0 {
		line += " из " + strconv.Itoa(f.ProteinGoal)
	}
	return line + " г"
}

func bulletBlock(title string, items []string) string {
	if len(items) == 0 {
		return ""
	}
	return title + "\n• " + strings.Join(items, "\n• ")
}

func blindText(lines []BlindLine) string {
	if len(lines) == 0 {
		return ""
	}
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		part := l.What
		if l.Reason != "" {
			part += " — " + l.Reason
		}
		if l.Remedy != "" {
			part += "; " + l.Remedy
		}
		parts = append(parts, part)
	}
	if len(parts) == 1 {
		return "Не видно: " + parts[0] + "."
	}
	return bulletBlock("Не видно", parts)
}

func telegramLength(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xFFFF {
			n++
		}
	}
	return n
}

func truncateLines(s string, budget int) string {
	if telegramLength(s) <= budget {
		return s
	}
	var b strings.Builder
	used := 0
	for _, line := range strings.Split(s, "\n") {
		cost := telegramLength(line) + 1
		if used+cost > budget-1 {
			break
		}
		b.WriteString(line + "\n")
		used += cost
	}
	return strings.TrimRight(b.String(), "\n") + "\n…"
}
