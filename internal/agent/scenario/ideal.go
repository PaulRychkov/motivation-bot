package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
)

// Ideal is a scripted model: for each user message of a scenario it makes the tool calls a good model would make,
// step by step, then answers from the results. It checks everything around the model (tools, services, prompt
// assembly, the loop) without the model's own randomness.
type Ideal struct {
	turns map[string]TurnSpec
}

// NewIdeal scripts the model for one scenario.
func NewIdeal(sc Scenario) *Ideal {
	m := map[string]TurnSpec{}
	for _, t := range sc.Turns {
		m[t.Say] = t
	}
	return &Ideal{turns: m}
}

const draftMark = "## Ответ, который собираются отправить\n"

func approval(in openrouter.ChatRequest) (string, bool) {
	matter := in.Messages[len(in.Messages)-1].Content
	switch system := in.Messages[0].Content; {
	case strings.HasPrefix(system, "Ты проверяешь одно"):
		return `{"done":true,"missing":""}`, true
	case strings.HasPrefix(system, "Ты нутрициолог"):
		return idealAppraisal(matter), true
	case strings.HasPrefix(system, "Человек увидел запись о своей еде"):
		return `{"all":"","foods":[]}`, true
	case strings.HasPrefix(system, "Человек написал с телефона, что он съел"):
		return `{"foods":[]}`, true
	case strings.HasPrefix(system, "Ты сверяешь список еды"):
		return `{"wrong":[]}`, true
	case strings.HasPrefix(system, "Ты разбираешь, чего Павел хочет"):
		return `{"task":"выполнить просьбу","needs":[{"must":"просьба выполнена","check":"text"}]}`, true
	case strings.HasPrefix(system, "Бот хочет задать"):
		return `{"needed":true,"why":"по сценарию"}`, true
	case strings.HasPrefix(system, "Ты приёмщик"):
		_, quote, _ := strings.Cut(matter, draftMark)
		if _, card, shown := strings.Cut(matter, "## Показано Павлу карточкой\n"); shown {
			quote, _, _ = strings.Cut(card, "\n\n")
		}
		raw, _ := json.Marshal(map[string]any{"needs": []map[string]any{{"id": 1, "met": true, "quote": quote}}, "doubts": []map[string]any{{"id": 1, "ok": true}, {"id": 2, "ok": true}, {"id": 3, "ok": true}}})
		return string(raw), true
	}
	return "", false
}

func (m *Ideal) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	if text, mine := approval(in); mine {
		return openrouter.Message{Role: "assistant", Content: text}, nil
	}
	start, spec := -1, TurnSpec{}
	for i := len(in.Messages) - 1; i >= 0; i-- {
		msg := in.Messages[i]
		if msg.Role != "user" {
			continue
		}
		if t, ok := m.turns[transcript.Strip(msg.Content)]; ok {
			start, spec = i, t
			break
		}
	}
	if start < 0 {
		return openrouter.Message{Role: "assistant", Content: "Не понял, о чём ты."}, nil
	}
	step := 0
	var results []string
	for _, msg := range in.Messages[start+1:] {
		if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			step++
		}
		if msg.Role == "tool" {
			results = append(results, msg.Content)
		}
	}
	if step < len(spec.Ideal) && in.ToolChoice != "none" && len(in.Tools) > 0 {
		var calls []openrouter.ToolCall
		for i, c := range spec.Ideal[step] {
			calls = append(calls, openrouter.ToolCall{
				ID: fmt.Sprintf("ideal_%d_%d", step, i), Type: "function",
				Function: openrouter.ToolCallFunction{Name: c.Name, Arguments: c.Args},
			})
		}
		return openrouter.Message{Role: "assistant", ToolCalls: calls}, nil
	}
	for _, r := range results {
		if strings.HasPrefix(r, "ошибка инструмента") {
			return openrouter.Message{Role: "assistant", Content: "Не получилось: " + shortErr(r)}, nil
		}
	}
	text := "Готово."
	if spec.IdealAnswer != nil {
		system := ""
		if len(in.Messages) > 0 {
			system = in.Messages[0].Content
		}
		text = spec.IdealAnswer(system, results)
	}
	return openrouter.Message{Role: "assistant", Content: text}, nil
}

// IdealCall is one tool call the scripted model makes.
type IdealCall struct {
	Name string
	Args string
}

// C is shorthand for one step with one call.
func C(name, args string) []IdealCall { return []IdealCall{{Name: name, Args: args}} }

var titleRe = regexp.MustCompile(`"title":"([^"]+)"`)

// titlesAnswer lists the task titles found in tool results, the way a model retells a list.
func titlesAnswer(_ string, results []string) string {
	seen := map[string]bool{}
	var titles []string
	for _, r := range results {
		for _, m := range titleRe.FindAllStringSubmatch(r, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				titles = append(titles, m[1])
			}
		}
	}
	if len(titles) == 0 {
		return "Задач нет."
	}
	return "Задачи: " + strings.Join(titles, ", ") + "."
}

// todayAnswer retells the "Сегодня" section of the system prompt.
func todayAnswer(system string, _ []string) string {
	i := strings.Index(system, "## Сегодня")
	if i < 0 {
		return "Не вижу плана на сегодня."
	}
	return strings.TrimSpace(system[i+len("## Сегодня"):])
}

// fieldAnswer retells one field of the last tool result.
func fieldAnswer(field, prefix string) func(string, []string) string {
	return func(_ string, results []string) string {
		if len(results) == 0 {
			return "Нет данных."
		}
		var v map[string]any
		if json.Unmarshal([]byte(results[len(results)-1]), &v) != nil {
			return "Нет данных."
		}
		return strings.TrimSpace(fmt.Sprintf("%s %v", prefix, v[field]))
	}
}

func shortErr(r string) string {
	r = strings.TrimPrefix(r, "ошибка инструмента: ")
	if i := strings.Index(r, "недоступен"); i >= 0 {
		r = r[:i+len("недоступен")] + ", попробуй чуть позже"
	}
	return r
}
