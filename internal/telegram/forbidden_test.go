package telegram

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func TestABlockedBotIsReportedToCore(t *testing.T) {
	fake, s := reactionStand(t, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
	outgoing(t, s, contracts.TgOutgoing{CorrelationID: "m1", ChatID: 100, Text: "привет"})
	if sent := fake.confirmations(); len(sent) != 1 || sent[0] != kafkax.TopicTgSent {
		t.Errorf("core was not told: %v", sent)
	}
}
