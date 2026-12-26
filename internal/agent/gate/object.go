package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type Ask func(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error)

const (
	objectTries  = 2
	temperature  = 0.0
	onlyObject   = "Прошлый ответ не разобран. Верни только один JSON-объект по схеме, без текста вокруг."
	answerTokens = 4000
)

var errNoObject = errors.New("в ответе модели нет JSON")

func decode(text string, into any) error {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return errNoObject
	}
	if err := json.NewDecoder(strings.NewReader(text[start:])).Decode(into); err != nil {
		return fmt.Errorf("%w: %v", errNoObject, err)
	}
	return nil
}

func askObject[T any](ctx context.Context, ask Ask, model, purpose, system, user string) (T, error) {
	var out T
	msgs := []openrouter.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}
	var failure error
	for range objectTries {
		resp, err := ask(ctx, purpose, openrouter.ChatRequest{Model: model, Temperature: openrouter.Float(temperature), MaxTokens: answerTokens, Messages: msgs})
		if err != nil {
			return out, err
		}
		text := resp.Content
		if strings.TrimSpace(text) == "" {
			text = resp.Reasoning
		}
		var parsed T
		if failure = decode(text, &parsed); failure == nil {
			return parsed, nil
		}
		if strings.TrimSpace(resp.Content) != "" {
			msgs = append(msgs, openrouter.Message{Role: "assistant", Content: resp.Content})
		}
		msgs = append(msgs, openrouter.Message{Role: "user", Content: onlyObject})
	}
	return out, failure
}

func Reading(ctx context.Context, ask Ask, model, purpose, prompt, matter string) ([]models.FoodWords, error) {
	got, err := askObject[struct {
		Foods []models.FoodWords `json:"foods"`
	}](ctx, ask, model, purpose, prompt, matter)
	return got.Foods, err
}

func Ways(ctx context.Context, ask Ask, model, purpose, prompt, matter string) (models.MealWays, error) {
	return askObject[models.MealWays](ctx, ask, model, purpose, prompt, matter)
}

type NamedFood struct {
	Words string `json:"words"`
	Means string `json:"means"`
	Row   int    `json:"row"`
}

type RowFault struct {
	Row   int    `json:"row"`
	Fault string `json:"fault"`
}

type FoodList struct {
	Foods []NamedFood `json:"foods"`
	Wrong []RowFault  `json:"wrong"`
}

func Foods(ctx context.Context, ask Ask, model, purpose, prompt, matter string) (FoodList, error) {
	return askObject[FoodList](ctx, ask, model, purpose, prompt, matter)
}

func (l FoodList) Check(rows []models.MealLine) models.FoodCheck {
	taken, last := make([]bool, len(rows)), 0
	var missed []models.MissedFood
	for _, food := range l.Foods {
		if food.Row >= 1 && food.Row <= len(rows) {
			taken[food.Row-1], last = true, food.Row
			continue
		}
		missed = append(missed, models.MissedFood{FoodWords: models.FoodWords{Words: food.Words, Food: food.Means}, After: last})
	}
	for i, food := range missed {
		if at := misnamed(rows, taken, food.Words); at >= 0 {
			taken[at], missed[i].Instead = true, at+1
		}
	}
	renamed := func(row int) bool {
		return slices.ContainsFunc(missed, func(food models.MissedFood) bool { return food.Instead == row })
	}
	var out models.FoodCheck
	faulty := make([]bool, len(rows))
	for _, wrong := range l.Wrong {
		if fault := strings.TrimSpace(wrong.Fault); fault != "" && wrong.Row >= 1 && wrong.Row <= len(rows) && !renamed(wrong.Row) {
			faulty[wrong.Row-1] = true
			out.Wrong = append(out.Wrong, "строка «"+rows[wrong.Row-1].Name+"»: "+fault)
		}
	}
	strange := false
	for i, row := range rows {
		if len(l.Foods) > 0 && !taken[i] && !faulty[i] {
			strange = true
			out.Wrong = append(out.Wrong, "строка «"+row.Name+"»: такой еды он не называл")
		}
	}
	for _, food := range missed {
		if strange && food.Instead == 0 {
			out.Wrong = append(out.Wrong, fmt.Sprintf("он написал «%s», это %s: такой строки нет", food.Words, food.Food))
			continue
		}
		out.Missed = append(out.Missed, food)
	}
	return out
}

func misnamed(rows []models.MealLine, taken []bool, words string) int {
	words = strings.ToLower(words)
	for i, row := range rows {
		if said := strings.ToLower(strings.TrimSpace(row.Said)); !taken[i] && said != "" && strings.Contains(words, said) {
			return i
		}
	}
	return -1
}

func clip(text string, limit int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= limit {
		return string(r)
	}
	return string(r[:limit]) + "…"
}
