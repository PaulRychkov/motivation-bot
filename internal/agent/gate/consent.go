package gate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	PurposeConsent = "Проверяю, просил ли он об этом"

	consentPatience = 20 * time.Second
	refusedCall     = "не сделано, данные прежние: "
	refusedAdvice   = ". Ответь на его слова текстом, другим вызовом это не обходи"
	refusedUnnamed  = "он об этом не просил"
)

var ownFacts = map[string]bool{"report_event": true}

type Consent struct {
	Ask    Ask
	Model  string
	Prompt string
	Dialog string
	Said   string

	forbidden error
}

type consent struct {
	Allowed *bool  `json:"allowed"`
	All     bool   `json:"all"`
	Why     string `json:"why"`
}

func (c consent) check() error {
	if c.Allowed == nil {
		return errors.New("нет поля allowed")
	}
	return nil
}

func (c consent) refusal() error {
	if !denied(c.Allowed) {
		return nil
	}
	why := strings.TrimRight(strings.TrimSpace(c.Why), ".")
	if why == "" {
		why = refusedUnnamed
	}
	return errors.New(refusedCall + why + refusedAdvice)
}

func (c *Consent) Refusal(ctx context.Context, tool, does string, args json.RawMessage) error {
	if c.forbidden != nil {
		return c.forbidden
	}
	ctx, cancel := context.WithTimeout(ctx, consentPatience)
	defer cancel()
	got, err := askObject[consent](ctx, c.Ask, c.Model, PurposeConsent, c.Prompt, c.matter(tool, does, args))
	if err != nil {
		return nil
	}
	refusal := got.refusal()
	switch {
	case refusal != nil && got.All:
		c.forbidden = refusal
	case ownFacts[tool]:
		return nil
	}
	return refusal
}

func (c *Consent) matter(tool, does string, args json.RawMessage) string {
	return "## Переписка\n" + c.Dialog +
		"\n## Последние слова Павла\n" + strings.TrimSpace(c.Said) + "\n" +
		"\n## Вызов, который помощник хочет сделать\n" + tool + " (" + does + ") " + clip(string(args), inputShown) + "\n"
}
