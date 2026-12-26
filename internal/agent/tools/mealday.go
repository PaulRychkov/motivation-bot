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

	dayIsFull  = "Калории дня уже набраны (цель %.0f): доесть сверх этого не советуй, только чем заменить съеденное в другой день."
	dayIsOver  = "Этот день прошёл, набрано %.0f %% цели (%.0f ккал): доесть за него уже нельзя, такого не советуй."
	dayHasRoom = "До цели осталось %.0f ккал из %.0f, это не больше %.0f г углеводов или белка либо %.0f г жира: всё, что советуешь доесть сегодня, вместе укладывается в этот остаток."
)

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

func (w *Wellness) mealsOfDay(ctx context.Context, said string) (string, error) {
	now := w.today()
	date, err := parsePastDay(said, now)
	if err != nil {
		return "", err
	}
	records, err := w.tasks.Records(ctx, tasksclient.RecordMeal, date, date)
	if err != nil {
		return "", err
	}
	loc := now.Location()
	var meals []models.DayMeal
	for _, r := range records {
		meal, err := models.DayMealOf(r)
		if err != nil {
			return "", err
		}
		if r.Date == date && len(meal.Lines) > 0 {
			meals = append(meals, meal)
		}
	}
	if len(meals) == 0 {
		return w.daysWithMeals(ctx, date)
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
	var day nutritionSummary
	if w.read(ctx, "/nutrition/overview", url.Values{"from": {date}, "to": {date}}, &day) == nil && day.Targets.Values["kcal"] > 0 {
		b.WriteString(goalText(day.Targets.Values["kcal"], total.Kcal, date < now.Format(isoDay)) + "\n")
	}
	return b.String(), nil
}

func (w *Wellness) daysWithMeals(ctx context.Context, date string) (string, error) {
	day, err := time.Parse(isoDay, date)
	if err != nil {
		return "", err
	}
	records, err := w.tasks.Records(ctx, tasksclient.RecordMeal, day.AddDate(0, 0, -daysAround).Format(isoDay), day.AddDate(0, 0, daysAround).Format(isoDay))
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
			return w.mealsOfDay(ctx, in.Date)
		})
}
