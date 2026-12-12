package logic

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	TelegramTextLimit  = 3900
	maxInsightsLength  = 1200
	maxActivityLines   = 10
	maxTitleLines      = 6
	maxNamedLines      = 4
	maxLabelRunes      = 32
	maxVideoTitleRunes = 60
)

type DayReportView struct {
	Report  DayReport     `json:"report"`
	Text    DayReportText `json:"text"`
	Message string        `json:"message"`
}

type DayReportText struct {
	Title         string `json:"title"`
	Justification string `json:"justification"`
	Facts         string `json:"facts_text"`
	Insights      string `json:"insights_text"`
}

func (t DayReportText) Fallback() string {
	return ComposeDayReport(t.Title, t.Justification, t.Facts, t.Insights)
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

func RenderDayReport(r DayReport) DayReportText {
	title := fmt.Sprintf("Итог дня, %s %s (%s–%s): %s/10", r.Weekday, reportDateText(r.Date), r.From, r.To, decimalText(r.Score))
	if r.Preliminary {
		title += fmt.Sprintf(" (оценка предварительная: данных %d%%)", r.CoveragePercent)
	}
	return DayReportText{
		Title:         title,
		Justification: deterministicJustification(r),
		Facts:         renderFacts(r),
		Insights:      renderInsights(r),
	}
}

func deterministicJustification(r DayReport) string {
	parts := []string{
		"продуктивно " + DurationText(r.ProductiveMinutes) + " из цели " + DurationText(r.TargetMinutes),
		distractionText(r),
		"самый длинный фокус " + DurationText(r.LongestFocus.Minutes),
	}
	return strings.Join(parts, ", ")
}

func distractionText(r DayReport) string {
	if !r.PhoneMeasured {
		return "отвлечения на телефоне не измерены"
	}
	return "отвлечения " + DurationText(r.DistractionMinutes)
}

func renderFacts(r DayReport) string {
	var b strings.Builder
	if gap := r.DataGap(); gap != "" {
		b.WriteString(gap + "\n\n")
	}
	fmt.Fprintf(&b, "Время по видам (%s):\n", DurationText(r.WindowMinutes))
	for _, c := range r.Classes {
		line := fmt.Sprintf("• %s — %s (%d%%)", c.Title, DurationText(c.Minutes), c.Percent)
		var notes []string
		if c.Class == ClassProductive && r.UnplacedProductive > 0 {
			notes = append(notes, DurationText(r.UnplacedProductive)+" на ноутбуке вне помидоров")
		}
		if c.Class == ClassDistraction && r.UnplacedPhoneDistr > 0 {
			notes = append(notes, DurationText(r.UnplacedPhoneDistr)+" по сводке телефона")
		}
		if c.Class == ClassDistraction && r.UnplacedDistraction > 0 {
			notes = append(notes, DurationText(r.UnplacedDistraction)+" на ноутбуке")
		}
		if len(notes) > 0 {
			line += ", из них " + strings.Join(notes, ", ")
		}
		if c.Class == ClassDistraction && !r.PhoneMeasured {
			line += ", телефон не измерен"
		}
		b.WriteString(line + "\n")
	}

	var summary []string
	if r.LongestFocus.Minutes > 0 {
		summary = append(summary, fmt.Sprintf("Самый длинный фокус: %s (%s–%s).", DurationText(r.LongestFocus.Minutes), r.LongestFocus.From, r.LongestFocus.To))
	} else {
		summary = append(summary, "Помидоров за день не было.")
	}
	switch {
	case r.Pickups == nil || r.PhoneScreenMinutes == nil:
		summary = append(summary, "Телефон: данных нет, отвлечения на нём не измерены.")
	case r.PhoneSummaryAt != "":
		summary = append(summary, fmt.Sprintf("Телефон: в приложениях %s, разблокировок %d — по сводке на %s, по часам не разложено.", DurationText(*r.PhoneScreenMinutes), *r.Pickups, r.PhoneSummaryAt))
	default:
		summary = append(summary, fmt.Sprintf("Телефон: экран %s, разблокировок %d.", DurationText(*r.PhoneScreenMinutes), *r.Pickups))
	}
	b.WriteString(strings.Join(summary, " ") + "\n")
	if line := sleepText(r.Sleep); line != "" {
		b.WriteString(line + "\n")
	}
	if line := workoutsText(r.Workouts); line != "" {
		b.WriteString(line + "\n")
	}
	if line := eventsText(r.Events); line != "" {
		b.WriteString(line + "\n")
	}
	b.WriteString(planLine(r.Plan) + "\n")

	if lines := r.Activities; len(lines) > 0 {
		b.WriteString("\nПо занятиям:\n")
		for i, a := range lines {
			if i == maxActivityLines {
				fmt.Fprintf(&b, "• и ещё %d\n", len(lines)-maxActivityLines)
				break
			}
			fmt.Fprintf(&b, "• %s — %s (%s)\n", shorten(a.Name, maxLabelRunes*2), DurationText(a.Minutes), a.Source)
		}
	}

	if hours := renderHours(r.Hours); hours != "" {
		b.WriteString("\nПо часам:\n" + hours)
	}

	var extra []string
	if line := renderTitles(r.YouTube); line != "" {
		extra = append(extra, "YouTube: "+line)
	}
	if line := renderNamed(r.Games); line != "" {
		extra = append(extra, "Игры: "+line)
	}
	if line := renderNamed(r.Social); line != "" {
		extra = append(extra, "Соцсети: "+line)
	}
	if len(extra) > 0 {
		b.WriteString("\n" + strings.Join(extra, "\n") + "\n")
	}

	b.WriteString("\n" + renderScoreParts(r.ScoreParts))
	if missing := r.Missing(); len(missing) > 0 {
		parts := make([]string, 0, len(missing))
		for _, m := range missing {
			parts = append(parts, m.Name+" — "+m.Note)
		}
		b.WriteString("\nНет данных: " + strings.Join(parts, "; ") + ".")
	}
	if r.PhoneApp != "" {
		b.WriteString("\nПриложение на телефоне: " + r.PhoneApp + ".")
	}
	return strings.TrimSpace(b.String())
}

func sleepText(s *SleepLine) string {
	if s == nil {
		return ""
	}
	line := fmt.Sprintf("Сон по браслету: %s–%s, %s", s.From, s.To, DurationText(s.Minutes))
	var stages []string
	if s.DeepMinutes > 0 {
		stages = append(stages, "глубокий "+DurationText(s.DeepMinutes))
	}
	if s.RemMinutes > 0 {
		stages = append(stages, "быстрый "+DurationText(s.RemMinutes))
	}
	if s.AwakeMinutes > 0 {
		stages = append(stages, "без сна "+DurationText(s.AwakeMinutes))
	}
	if len(stages) > 0 {
		line += " (" + strings.Join(stages, ", ") + ")"
	}
	return line + "."
}

func workoutsText(ws []WorkoutLine) string {
	if len(ws) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ws))
	for _, w := range ws {
		parts = append(parts, fmt.Sprintf("%s–%s %s (%s)", w.From, w.To, w.Title, DurationText(w.Minutes)))
	}
	return "Тренировки по браслету: " + strings.Join(parts, "; ") + "."
}

var eventSourceTexts = map[string]string{
	EventByPlan:      "по плану",
	EventByConfirmed: "старт подтверждён",
	EventByWorkout:   "по браслету",
	EventByChain:     "сдвинуто за фактом",
}

// eventsText lists the day's offline events with where their times come from. Days where every
// event simply followed the plan get no line: the activities already show them.
func eventsText(events []EventLine) string {
	factual := false
	for _, e := range events {
		if e.Source != EventByPlan {
			factual = true
			break
		}
	}
	if !factual {
		return ""
	}
	parts := make([]string, 0, len(events))
	for _, e := range events {
		switch e.Source {
		case EventByDeclined:
			parts = append(parts, e.Title+" — старт не подтверждён")
		case EventByPending:
			parts = append(parts, e.Title+" — время пока не известно")
		default:
			to := e.To
			if e.Open {
				to = "сейчас"
			}
			parts = append(parts, fmt.Sprintf("%s–%s %s (%s)", e.From, to, e.Title, eventSourceTexts[e.Source]))
		}
	}
	return "События по факту: " + strings.Join(parts, "; ") + "."
}

func planLine(p PlanStats) string {
	if p.Percent == nil {
		return "План: данных о плане нет."
	}
	var parts []string
	if p.PomodoroTotal > 0 {
		parts = append(parts, fmt.Sprintf("помидоры %s из %d", strings.Replace(strconv.FormatFloat(p.PomodoroCredit, 'f', -1, 64), ".", ",", 1), p.PomodoroTotal))
	}
	if p.EffortTotal > 0 {
		parts = append(parts, fmt.Sprintf("задачи на объём %d из %d", p.EffortDone, p.EffortTotal))
	}
	return fmt.Sprintf("План: %d%% — %s.", *p.Percent, strings.Join(parts, ", "))
}

func renderHours(hours []HourLine) string {
	var b strings.Builder
	for i := 0; i < len(hours); i++ {
		h := hours[i]
		if onlyUnknown(h) {
			j := i
			for j+1 < len(hours) && onlyUnknown(hours[j+1]) {
				j++
			}
			fmt.Fprintf(&b, "%s–%s без данных\n", h.From, hours[j].To)
			i = j
			continue
		}
		parts := make([]string, 0, len(h.Parts))
		for _, p := range h.Parts {
			text := fmt.Sprintf("%s %d", classTitles[p.Class], p.Minutes)
			if p.Top != "" {
				text += " (" + shorten(p.Top, maxLabelRunes) + ")"
			}
			parts = append(parts, text)
		}
		fmt.Fprintf(&b, "%s %s\n", h.From, strings.Join(parts, ", "))
	}
	return b.String()
}

func onlyUnknown(h HourLine) bool {
	return len(h.Parts) == 1 && h.Parts[0].Class == ClassUnknown
}

func renderTitles(lines []TitleLine) string {
	if len(lines) == 0 {
		return ""
	}
	parts := make([]string, 0, maxTitleLines+1)
	for i, l := range lines {
		if i == maxTitleLines {
			parts = append(parts, fmt.Sprintf("и ещё %d", len(lines)-maxTitleLines))
			break
		}
		text := "«" + shorten(l.Title, maxVideoTitleRunes) + "»"
		if l.Channel != "" {
			text += " (" + shorten(l.Channel, maxLabelRunes) + ")"
		}
		var meta []string
		if l.Minutes > 0 {
			meta = append(meta, DurationText(l.Minutes))
		}
		if l.Source != sourcePhone {
			meta = append(meta, l.Source)
		}
		if l.At != "" {
			meta = append(meta, l.At)
		}
		if len(meta) > 0 {
			text += " — " + strings.Join(meta, ", ")
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "; ")
}

func renderNamed(items []NamedMinutes) string {
	if len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, maxNamedLines)
	for i, it := range items {
		if i == maxNamedLines {
			break
		}
		parts = append(parts, fmt.Sprintf("%s — %s (%s)", shorten(it.Name, maxLabelRunes), DurationText(it.Minutes), it.Source))
	}
	return strings.Join(parts, "; ")
}

func renderScoreParts(parts []ScorePart) string {
	texts := make([]string, 0, len(parts))
	for _, p := range parts {
		if p.Max == 0 {
			if p.Points < 0 {
				texts = append(texts, fmt.Sprintf("%s −%s", p.Title, decimalText(-p.Points)))
			}
			continue
		}
		texts = append(texts, fmt.Sprintf("%s %s из %s", p.Title, decimalText(p.Points), strings.TrimSuffix(decimalText(p.Max), ",0")))
	}
	return "Из чего оценка: " + strings.Join(texts, " · ") + "."
}

func renderInsights(r DayReport) string {
	return strings.Join([]string{
		"Хорошо: " + goodText(r),
		"Плохо: " + badText(r),
		"Завтра: " + tomorrowText(r),
	}, "\n")
}

func goodText(r DayReport) string {
	var items []string
	if r.ProductiveMinutes >= r.TargetMinutes {
		items = append(items, "цель по продуктивному времени выполнена — "+DurationText(r.ProductiveMinutes))
	}
	if r.LongestFocus.Minutes >= 60 {
		items = append(items, fmt.Sprintf("длинный фокус %s (%s–%s)", DurationText(r.LongestFocus.Minutes), r.LongestFocus.From, r.LongestFocus.To))
	}
	if r.SportMinutes > 0 {
		items = append(items, "спорт "+DurationText(r.SportMinutes))
	}
	if r.Pickups != nil && r.DistractionMinutes <= 30 && r.UnknownMinutes*2 <= r.WindowMinutes {
		items = append(items, "отвлечений всего "+DurationText(r.DistractionMinutes))
	}
	if r.Plan.Percent != nil && *r.Plan.Percent >= 80 {
		items = append(items, fmt.Sprintf("план выполнен на %d%%", *r.Plan.Percent))
	}
	if len(items) == 0 {
		return "заметных плюсов по данным нет."
	}
	if len(items) > 2 {
		items = items[:2]
	}
	return strings.Join(items, "; ") + "."
}

func badText(r DayReport) string {
	var items []string
	if r.DistractionMinutes >= 60 {
		text := "отвлечения " + DurationText(r.DistractionMinutes)
		if len(r.TopDistractions) > 0 {
			top := r.TopDistractions[0]
			text += fmt.Sprintf(", больше всего — %s (%s)", top.Name, DurationText(top.Minutes))
		}
		items = append(items, text)
	}
	if r.ProductiveMinutes*2 < r.TargetMinutes {
		items = append(items, "продуктивно только "+DurationText(r.ProductiveMinutes)+" из цели "+DurationText(r.TargetMinutes))
	}
	if r.ProductiveMinutes > 0 && r.LongestFocus.Minutes < 45 {
		items = append(items, "нет длинного фокуса: максимум "+DurationText(r.LongestFocus.Minutes))
	}
	if r.Pickups != nil && *r.Pickups > 100 {
		items = append(items, fmt.Sprintf("%d разблокировок телефона", *r.Pickups))
	}
	if r.UnknownMinutes >= 180 {
		items = append(items, DurationText(r.UnknownMinutes)+" без данных — день записан не полностью")
	}
	if len(items) == 0 {
		return "серьёзных потерь времени не видно."
	}
	if len(items) > 2 {
		items = items[:2]
	}
	return strings.Join(items, "; ") + "."
}

func tomorrowText(r DayReport) string {
	weakest, weakestRatio := "", 2.0
	for _, p := range r.ScoreParts {
		if p.Max <= 0 || (p.Key == "balance" && !r.PhoneMeasured) {
			continue
		}
		if ratio := p.Points / p.Max; ratio < weakestRatio {
			weakest, weakestRatio = p.Key, ratio
		}
	}
	switch weakest {
	case "balance":
		if len(r.TopDistractions) > 0 {
			return fmt.Sprintf("убрать %s до конца работы: первые два часа дня без него.", r.TopDistractions[0].Name)
		}
		return "первые два часа дня держать телефон в другой комнате."
	case "volume":
		return fmt.Sprintf("первый помидор — в первый час дня, цель — %s продуктивного времени.", DurationText(r.TargetMinutes))
	case "focus":
		return "один блок фокуса на 90 минут без телефона до обеда."
	case "sport":
		return "не пропускать тренировку из расписания."
	case "plan":
		if r.Plan.LargestLeftover != "" {
			return fmt.Sprintf("начать день с «%s» — у неё самый большой остаток.", r.Plan.LargestLeftover)
		}
		return "начать день с самой большой незакрытой задачи."
	}
	return "повторить сегодняшний ритм."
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

func ComposeDayReport(title, justification, facts, insights string) string {
	head := strings.TrimSpace(title)
	if j := strings.TrimSpace(justification); j != "" {
		head += " — " + j
	}
	insights = truncateLines(strings.TrimSpace(insights), maxInsightsLength)
	facts = strings.TrimSpace(facts)
	budget := TelegramTextLimit - telegramLength(head) - telegramLength(insights) - 4
	if budget < 200 {
		budget = 200
	}
	facts = truncateLines(facts, budget)
	parts := []string{head}
	for _, p := range []string{facts, insights} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return truncateLines(strings.Join(parts, "\n\n"), TelegramTextLimit)
}
