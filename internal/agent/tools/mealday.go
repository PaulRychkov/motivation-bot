package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	daysAround   = 3
	kcalPerCarbs = 4.0
	kcalPerFat   = 9.0
	leastSnack   = 100.0

	dayScored  = "Оценка рациона этого дня по записанному: %s."
	dayIsFull  = "Калории дня уже набраны (цель %.0f): доесть сверх этого не советуй, только чем заменить съеденное в другой день."
	dayIsOver  = "Этот день прошёл, набрано %.0f %% цели (%.0f ккал): доесть за него уже нельзя, такого не советуй."
	dayHasRoom = "До цели осталось %.0f ккал из %.0f, это не больше %.0f г углеводов или белка либо %.0f г жира: всё, что советуешь доесть сегодня, вместе укладывается в этот остаток."
)

func macrosLine(m models.Macros) string {
	if m == (models.Macros{Kcal: m.Kcal}) {
		return fmt.Sprintf("%.0f ккал", m.Kcal)
	}
	return fmt.Sprintf("%.0f ккал · Б %.0f · Ж %.0f · У %.0f", m.Kcal, m.Protein, m.Fat, m.Carbs)
}

func LineText(l models.MealLine) string {
	var b strings.Builder
	b.WriteString(l.Name)
	if l.Said != "" {
		fmt.Fprintf(&b, " [слова о количестве: %s]", l.Said)
	}
	if len(l.Flags) > 0 {
		fmt.Fprintf(&b, " [учтено: %s]", strings.Join(l.Flags, ", "))
	}
	fmt.Fprintf(&b, ": %.0f г, %.0f ккал, Б %.0f, Ж %.0f, У %.0f", l.Grams, l.Kcal, l.Protein, l.Fat, l.Carbs)
	if !l.Weighed && l.Low > 0 && l.High > l.Low {
		fmt.Fprintf(&b, "; вес оценён, пределы %.0f–%.0f г", l.Low, l.High)
	}
	if l.Basis != "" {
		b.WriteString("; " + l.Basis)
	}
	return b.String()
}

func LinesText(lines []models.MealLine) string {
	var b strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, LineText(l))
	}
	sum := totalOf(lines)
	fmt.Fprintf(&b, "Итого: %.0f ккал, Б %.0f, Ж %.0f, У %.0f\n", sum.Kcal, sum.Protein, sum.Fat, sum.Carbs)
	return b.String()
}

func totalOf(lines []models.MealLine) models.Macros {
	var out models.Macros
	for _, l := range lines {
		out.Kcal, out.Protein, out.Fat, out.Carbs = out.Kcal+l.Kcal, out.Protein+l.Protein, out.Fat+l.Fat, out.Carbs+l.Carbs
	}
	return out
}

func dayTotal(meals []models.DayMeal) models.Macros {
	var all []models.MealLine
	for _, m := range meals {
		all = append(all, m.Lines...)
	}
	return totalOf(all)
}

func mealText(m models.DayMeal) string {
	return fmt.Sprintf("Запись #%s «%s»:\n%s", m.Number, m.Title, LinesText(m.Lines))
}

func BesideText(lines []models.MealLine, beside []models.DayMeal) string {
	if len(beside) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Другие записи этого же дня:\n")
	for _, m := range beside {
		b.WriteString(mealText(m))
	}
	fmt.Fprintf(&b, "Весь день, все записи вместе: %s\n", macrosLine(dayTotal(append(slices.Clone(beside), models.DayMeal{Lines: lines}))))
	return b.String()
}

func leftText(goal, eaten float64) string {
	left := math.Round(goal - eaten)
	if left < leastSnack {
		return fmt.Sprintf(dayIsFull, goal)
	}
	return fmt.Sprintf(dayHasRoom, left, goal, left/kcalPerCarbs, left/kcalPerFat)
}

func goalText(goal, eaten float64, past bool) string {
	if past {
		return fmt.Sprintf(dayIsOver, eaten/goal*100, goal)
	}
	return leftText(goal, eaten)
}

func (w *Wellness) DayMeals(ctx context.Context, said string) (string, error) {
	now := w.today()
	date, err := parsePastDay(said, now)
	if err != nil {
		return "", err
	}
	from, to, err := daysNear(date, oddSpanDays)
	if err != nil {
		return "", err
	}
	records, err := w.tasks.Records(ctx, tasksclient.RecordMeal, from, to)
	if err != nil {
		return "", err
	}
	loc := now.Location()
	var meals, near []models.DayMeal
	for _, r := range records {
		meal, err := models.DayMealOf(r)
		if err != nil && r.Date == date {
			return "", err
		}
		if err != nil || len(meal.Lines) == 0 {
			continue
		}
		near = append(near, meal)
		if r.Date == date {
			meals = append(meals, meal)
		}
	}
	if len(meals) == 0 {
		return w.daysWithMeals(ctx, date)
	}
	if err := markOdd(meals, near); err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Еда за %s, записей: %d.\n", date, len(meals))
	for _, m := range meals {
		if m.At != nil {
			b.WriteString(m.At.In(loc).Format("15:04") + " ")
		}
		b.WriteString(mealText(m))
	}
	total := dayTotal(meals)
	fmt.Fprintf(&b, "Весь день: %s\n", macrosLine(total))
	if left := w.dayGoal(ctx, date, total.Kcal); left != "" {
		b.WriteString(left + "\n")
	}
	return b.String(), nil
}

func (w *Wellness) dayGoal(ctx context.Context, date string, eaten float64) string {
	var day nutritionSummary
	if w.read(ctx, "/nutrition/overview", url.Values{"from": {date}, "to": {date}}, &day) != nil || day.Targets.Values["kcal"] <= 0 {
		return ""
	}
	out := goalText(day.Targets.Values["kcal"], eaten, date < w.today().Format(isoDay))
	if score := scoreText(day.Score, day.Parts); score != "" {
		out += "\n" + fmt.Sprintf(dayScored, score)
	}
	return out
}

func daysNear(date string, span int) (from, to string, err error) {
	day, err := time.Parse(isoDay, date)
	if err != nil {
		return "", "", err
	}
	return day.AddDate(0, 0, -span).Format(isoDay), day.AddDate(0, 0, span).Format(isoDay), nil
}

func (w *Wellness) daysWithMeals(ctx context.Context, date string) (string, error) {
	from, to, err := daysNear(date, daysAround)
	if err != nil {
		return "", err
	}
	records, err := w.tasks.Records(ctx, tasksclient.RecordMeal, from, to)
	if err != nil {
		return "", err
	}
	var days []string
	for _, r := range records {
		if !slices.Contains(days, r.Date) {
			days = append(days, r.Date)
		}
	}
	slices.Sort(days)
	out := fmt.Sprintf("За %s еда не записана.", date)
	if len(days) > 0 {
		out += " Рядом еда есть за: " + strings.Join(days, ", ") + "."
	}
	return out + "\n", nil
}

func (w *Wellness) addMealsOfDay(s *Static) {
	s.Add("meals_of_day",
		"Вся еда одного дня: каждая запись с номером, её строки с граммами, калориями, БЖУ и тем, откуда число, и итог дня. Когда Павел просит список или итог за день: «что я ел вчера», «напиши весь список», «сколько вышло за день».",
		obj(map[string]any{"date": prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»; пусто — сегодня")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return w.DayMeals(ctx, in.Date)
		})
}
