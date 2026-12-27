package tools

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const ChoiceTool = "ask_choice"

func NewChoiceTool(s Scope) *Static {
	to := NewStatic()
	to.Add(ChoiceTool,
		"Спросить Павла кнопками: короткий вопрос и от 2 до 12 вариантов. Только когда от его ответа зависит, что делать, а узнать это больше негде и решить самому нельзя. Вопрос он увидит сразу, текстом его не повторяй.",
		obj(map[string]any{
			"question": prop("string", "короткий вопрос"),
			"options":  listOf(prop("string", ""), "варианты, каждый до 40 знаков"),
			"multiple": prop("boolean", "можно выбрать несколько"),
		}, "question", "options"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in models.ChoiceRequest
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if s.MayAsk != nil {
				if err := s.MayAsk(ctx, in.Question+" ("+strings.Join(in.Options, " / ")+")"); err != nil {
					return "", err
				}
			}
			card, err := s.open(ctx, models.FormOpening{Kind: forms.KindChoice, Choice: &in})
			if err != nil {
				return "", err
			}
			return "Вопрос показан Павлу:\n" + card.Text, nil
		})
	return to
}
