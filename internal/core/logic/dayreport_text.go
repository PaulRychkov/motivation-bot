package logic

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	TelegramTextLimit = 3900
	maxLabelRunes     = 32
	maxTaskRunes      = 48
	gapsInTitle       = 2
	wellCovered       = 95
	otherWork         = "остальное"
	pomodoroMinutes   = 25
	maxWorkNames      = 4
	worthNamingAway   = 60
	worthNaming       = 5
)

type DayReportView struct {
	Report  DayReport      `json:"report"`
	Message string         `json:"message"`
	Sent    *SentDayReport `json:"sent,omitempty"`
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

func timesText(v float64) string {
	if whole := math.Round(v*10) / 10; whole == math.Trunc(whole) {
		return strconv.Itoa(int(whole)) + " " + texts.Plural(int(whole), "раз", "раза", "раз")
	}
	return decimalText(v) + " раза"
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
		blocks = append(blocks, "Следующий шаг: "+r.Review.Tomorrow+".")
	}
	blocks = append(blocks, scoreNote(r), blindText(r.Blind))
	kept := blocks[:0]
	for _, b := range blocks {
		if b != "" {
			kept = append(kept, b)
		}
	}
	return truncateLines(strings.Join(kept, "\n\n"), TelegramTextLimit)
}

const reportUpdated = "\n\nДополнен "

func MarkUpdated(text, date string, at time.Time) string {
	when := "в " + at.Format("15:04")
	if at.Format("2006-01-02") != date {
		when = at.Format("02.01") + " " + when
	}
	return text + reportUpdated + when + "."
}

func WithoutUpdateMark(text string) string {
	if at := strings.LastIndex(text, reportUpdated); at >= 0 && !strings.Contains(text[at+len(reportUpdated):], "\n") {
		return text[:at]
	}
	return text
}

func reportTitle(r DayReport) string {
	title := "Итог дня, " + r.Weekday + " " + reportDateText(r.Date)
	worked := ": " + DurationText(r.ProductiveMinutes) + " полезного времени из " + DurationText(r.TargetMinutes)
	if r.Review.told[tellIdle] || r.Review.told[tellVolume] {
		worked = ""
	}
	switch {
	case r.thin():
		return title + ": данных почти нет, известно " + strconv.Itoa(r.CoveragePercent) + "% дня"
	case r.Score != nil:
		title += worked + ", оценка " + pointsText(*r.Score) + " из " + strconv.Itoa(scoreScale)
		return title + uncountedText(r)
	case !r.measured && r.FocusMinutes == 0 && !r.PhoneMeasured:
		return title + ": данных почти нет"
	case !r.measured && r.FocusMinutes == 0:
		return title + ": ноутбук не виден, оценки нет"
	}
	return title + worked + ", без оценки"
}

func uncountedText(r DayReport) string {
	gaps := gapTitles(r.ScoreGaps)
	switch {
	case !r.gapsInTitle():
		return " по неполным данным"
	case len(gaps) > 0:
		return " (не учтено: " + strings.Join(gaps, ", ") + ")"
	}
	return ""
}

func (r DayReport) gapsInTitle() bool { return !r.Preliminary && len(r.ScoreGaps) <= gapsInTitle }

func gapTitles(gaps []ScoreGap) []string {
	titles := make([]string, 0, len(gaps))
	for _, g := range gaps {
		titles = append(titles, g.Title)
	}
	return titles
}

func pointsText(v float64) string {
	return strings.TrimSuffix(decimalText(v), ",0")
}

func scoreNote(r DayReport) string {
	if r.Score == nil {
		if r.measured && r.workUnseen {
			return "Оценки нет: помидоров не было, а ноутбук записал меньше часа, оценить работу не по чему."
		}
		if r.thin() {
			return "Оценки нет: по такому куску день не оценить."
		}
		return ""
	}
	if !r.Preliminary && len(r.ScoreGaps) == 0 {
		return ""
	}
	var notes []string
	if gaps := gapTitles(r.ScoreGaps); len(gaps) > 0 && !r.gapsInTitle() {
		notes = append(notes, "В оценку не вошло: "+strings.Join(gaps, ", ")+".")
	}
	if r.CoveragePercent < wellCovered {
		notes = append(notes, "Данные есть за "+strconv.Itoa(r.CoveragePercent)+"% дня.")
	}
	return strings.Join(notes, " ")
}

func outsidePlanText(minutes int) string {
	if minutes < worthNaming {
		return ""
	}
	return "Полезное вне плана " + DurationText(minutes)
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
	told := r.Review.told
	if !told[tellSleep] {
		add(sleepText(r))
	}
	add(workText(r))
	add(outsidePlanText(r.UnplannedMinutes))
	if f := r.LongestFocus; f.Minutes > 0 && !told[tellFocus] {
		add("Самый длинный фокус " + DurationText(f.Minutes) + ", " + f.From + "–" + f.To)
	}
	add(pomodoroText(r.Plan))
	add(effortsText(r.Efforts, told[tellTasks] || r.thin()))
	if !told[tellWorkout] {
		add(workoutsText(r.Workouts))
		add(toldWorkoutsText(r.ToldWorkouts))
	}
	out = append(out, r.Training.lines()...)
	if r.PhoneMeasured && r.DistractionMinutes > 0 && !told[tellDistraction] {
		add(distractionText(r))
	}
	if r.AwayMinutes >= worthNamingAway {
		add("Не за экраном " + DurationText(r.AwayMinutes))
	}
	add(studyText(r.Study))
	return append(out, foodLines(r.Food, r.Diet)...)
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

const (
	cutNight = "Сон с %s, сколько всего — неизвестно: браслет передал ночь только до %s"
	awakeAt  = ", первая активность в %s"
)

func nightText(s SleepLine) string {
	if s.Cut {
		line := fmt.Sprintf(cutNight, s.From, s.To)
		if s.AwakeAt != "" {
			line += fmt.Sprintf(awakeAt, s.AwakeAt)
		}
		return line
	}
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
	var parts []string
	rest := r.ProductiveMinutes
	for _, a := range r.Activities {
		if a.Class == ClassProductive && a.Minutes >= worthNaming && len(parts) < maxWorkNames {
			parts = append(parts, ShortText(a.Name, maxLabelRunes)+" "+DurationText(a.Minutes))
			rest -= a.Minutes
		}
	}
	line := "Полезное время с " + r.WorkFrom + " до " + r.WorkTo
	if len(parts) == 0 {
		return line
	}
	if rest > 0 {
		parts = append(parts, otherWork+" "+DurationText(rest))
	}
	return line + ": " + strings.Join(parts, ", ")
}

func effortsText(efforts []EffortLine, untouchedTold bool) string {
	parts := make([]string, 0, len(efforts))
	for _, e := range efforts {
		switch {
		case untouchedTold && e.untouched():
		case e.Closed:
			parts = append(parts, e.Title+" ✓")
		case e.Goal > 0:
			part := fmt.Sprintf("%s %d из %d мин", e.Title, e.Done, e.Goal)
			if e.ByPomodoro {
				part += " (" + pomodorosText(e.Done) + ")"
			}
			parts = append(parts, part)
		default:
			parts = append(parts, e.Title+" "+DurationText(e.Done))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Задачи: " + strings.Join(parts, ", ")
}

func pomodorosText(minutes int) string {
	if minutes%pomodoroMinutes == 0 {
		return texts.Count(minutes/pomodoroMinutes, "помидор", "помидора", "помидоров")
	}
	return decimalText(float64(minutes)/pomodoroMinutes) + " помидора"
}

func workoutsText(ws []WorkoutLine) string {
	if len(ws) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ws))
	for _, w := range ws {
		part := fmt.Sprintf("%s %s–%s, %s", w.Title, w.From, w.To, DurationText(w.Minutes))
		if measured := w.measuredWords(); measured != "" {
			part += ", " + measured
		}
		parts = append(parts, part)
	}
	return "Тренировка: " + strings.Join(parts, "; ")
}

func toldWorkoutsText(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "Тренировка с твоих слов: " + strings.Join(names, "; ")
}

func studyText(s *StudyLine) string {
	if s == nil || s.WeekGoal <= 0 {
		return ""
	}
	if s.Minutes == 0 && s.Answers == 0 {
		if s.WeekDays >= s.WeekGoal {
			return ""
		}
		return "Учёба: в этот день не было, " + weekText(*s)
	}
	parts := make([]string, 0, len(s.Lessons)+2)
	for _, lesson := range s.Lessons {
		parts = append(parts, "урок «"+ShortText(lesson, maxLabelRunes)+"»")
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
