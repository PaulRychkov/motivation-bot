package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

type Ask func(ctx context.Context, purpose string, req openrouter.ChatRequest) (openrouter.Message, error)

const (
	objectTries  = 2
	temperature  = 0.0
	onlyObject   = "Прошлый ответ не разобран. Верни только один JSON-объект по схеме, без текста вокруг."
	answerTokens = 8000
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

func askObject[T interface{ check() error }](ctx context.Context, ask Ask, model, purpose, system, user string) (T, error) {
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
			failure = parsed.check()
		}
		if failure == nil {
			return parsed, nil
		}
		if strings.TrimSpace(resp.Content) != "" {
			msgs = append(msgs, openrouter.Message{Role: "assistant", Content: resp.Content})
		}
		msgs = append(msgs, openrouter.Message{Role: "user", Content: onlyObject})
	}
	return out, failure
}

func clip(text string, limit int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= limit {
		return string(r)
	}
	return string(r[:limit]) + "…"
}
