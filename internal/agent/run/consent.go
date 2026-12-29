package run

import (
	"context"
	"encoding/json"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

var harmless = map[string]bool{"save_note": true, "set_intervention_outcome": true}

type consulted struct {
	tools.Source
	consent *gate.Consent
}

func (c consulted) Execute(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if does := tools.ActionLabel(name); does != "" && !showing[name] && !harmless[name] {
		if refusal := c.consent.Refusal(ctx, name, does, args); refusal != nil {
			return "", true, refusal
		}
	}
	return c.Source.Execute(ctx, name, args)
}
