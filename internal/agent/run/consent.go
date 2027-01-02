package run

import (
	"context"
	"encoding/json"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var harmless = map[string]bool{"save_note": true}

type consulted struct {
	tools.Source
	consent *gate.Consent
}

func goesOn(name string, args json.RawMessage) bool {
	var in struct {
		Outcome string `json:"outcome"`
	}
	return name == "set_intervention_outcome" && json.Unmarshal(args, &in) == nil && in.Outcome != models.OutcomeRefused
}

func (c consulted) Execute(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if does := tools.ActionLabel(name); does != "" && !showing[name] && !harmless[name] && !goesOn(name, args) {
		if refusal := c.consent.Refusal(ctx, name, does, args); refusal != nil {
			return "", true, refusal
		}
	}
	return c.Source.Execute(ctx, name, args)
}
