package foodphoto

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	Failed = "\n[фото разобрать не удалось]"
	rule   = "Разбор сделал код: веса и состав посчитаны, снимки сведены."
)

func oneDecimal(x float64) float64 { return math.Round(x*10) / 10 }

func gramsText(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

func (p *Pipeline) Describe(ctx context.Context, out Outcome, photos int) (string, []Block) {
	if !out.Result.Food {
		text := strings.TrimSpace(out.Result.Text)
		if text == "" {
			return Failed, nil
		}
		return "\n[на фото: " + text + "]", nil
	}
	var lines []portion.Line
	for _, meal := range out.Result.Meals {
		for _, it := range meal.Items {
			lines = append(lines, it.Line())
		}
	}
	if len(lines) == 0 {
		if text := strings.TrimSpace(out.Vision.Scene.Text); text != "" {
			return "\n[на фото еда, но блюда по отдельности не видны: " + text + "]", nil
		}
		return Failed, nil
	}
	estimated := p.Estimate(ctx, lines).Items
	blocks := make([]Block, 0, len(out.Result.Meals))
	next := 0
	for i, meal := range out.Result.Meals {
		block := Block{Number: i + 1, Eaten: meal.Eaten}
		for _, n := range meal.Photos {
			block.Photos = append(block.Photos, int(n))
		}
		for _, it := range meal.Items {
			block.Items = append(block.Items, p.mealItem(it, lines[next], estimated[next]))
			next++
		}
		blocks = append(blocks, block)
	}
	return summary(photos, blocks, out.Result.Notes), blocks
}

func summary(photos int, blocks []Block, notes []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n[на фото еда, снимков: %d. %s", photos, rule)
	for _, block := range blocks {
		b.WriteString("\n")
		b.WriteString(title(block, len(blocks)))
		b.WriteString(": ")
		parts := make([]string, len(block.Items))
		for i, it := range block.Items {
			parts[i] = itemText(it)
		}
		b.WriteString(strings.Join(parts, "; "))
		b.WriteString(".")
	}
	b.WriteString("\n")
	b.WriteString(instruction(blocks))
	if len(notes) > 0 {
		b.WriteString("\nЗамечания: ")
		b.WriteString(strings.Join(notes, "; "))
	}
	b.WriteString("]")
	return b.String()
}

func instruction(blocks []Block) string {
	calls := make([]string, len(blocks))
	for i, b := range blocks {
		calls[i] = fmt.Sprintf("photo=%d", b.Number)
	}
	call := "вызови log_meal с " + strings.Join(calls, " и отдельно с ")
	return "Запиши: " + call + ", items не переписывай. Если Павел в подписи назвал вес или добавил продукт, передай в items только его."
}

func title(b Block, total int) string {
	name := fmt.Sprintf("Блок %d", b.Number)
	if total > 1 {
		name = fmt.Sprintf("Блок %d из %d", b.Number, total)
	}
	if len(b.Photos) > 0 {
		list := make([]string, len(b.Photos))
		for i, n := range b.Photos {
			list[i] = strconv.Itoa(n)
		}
		name += " (снимки " + strings.Join(list, ", ") + ")"
	}
	if b.Eaten {
		name += ", съедено: до еды минус после еды"
	}
	return name
}

func itemText(it models.MealItem) string {
	switch {
	case it.Grams > 0:
		return fmt.Sprintf("%s: %s г", it.Name, gramsText(it.Grams))
	case it.Guess > 0 && it.GuessLow > 0 && it.GuessHigh > 0:
		return fmt.Sprintf("%s: %s г (%s–%s)", it.Name, gramsText(it.Guess), gramsText(it.GuessLow), gramsText(it.GuessHigh))
	case it.Guess > 0:
		return fmt.Sprintf("%s: %s г", it.Name, gramsText(it.Guess))
	case strings.TrimSpace(it.Amount) != "":
		return fmt.Sprintf("%s: %s", it.Name, it.Amount)
	}
	return it.Name + ": обычная порция"
}

func (p *Pipeline) mealItem(it portion.PhotoItem, line portion.Line, est portion.Item) models.MealItem {
	out := models.MealItem{
		Name: it.Name, English: line.English, Amount: line.Amount, Grams: line.Grams, Group: line.Group, State: line.State,
		Flags: line.Flags, Guess: line.Guess, GuessLow: line.GuessLow, GuessHigh: line.GuessHigh,
	}
	if out.State == string(portion.StateUnknown) {
		out.State = ""
	}
	per100 := portion.Nutrients(nil)
	switch {
	case len(it.Per100) > 0:
		per100 = it.Per100
	case len(est.Table) > 0:
		per100, out.Food = est.Table, est.FoodName
	}
	if per100[portion.Kcal] > 0 {
		out.Per100 = map[string]float64{
			portion.Kcal: oneDecimal(per100[portion.Kcal]), portion.Protein: oneDecimal(per100[portion.Protein]),
			portion.Fat: oneDecimal(per100[portion.Fat]), portion.Carbs: oneDecimal(per100[portion.Carbs]),
			portion.Fiber: oneDecimal(per100[portion.Fiber]),
		}
	}
	return out
}
