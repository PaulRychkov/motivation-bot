package run

import (
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

func TestTheDayReportGoesOutAsCoreWroteIt(t *testing.T) {
	svc := &Service{Prompts: prompts.New(t.TempDir(), nil, Fallbacks)}
	req := contracts.AgentRequest{Kind: models.KindDayReport, Context: map[string]any{"text": " Итог дня, чт 10.12\nПодъём в 10:13.\n"}}
	if got := svc.dayReportMessage(req); got != "Итог дня, чт 10.12\nПодъём в 10:13." {
		t.Errorf("text %q", got)
	}
	if got := svc.dayReportMessage(contracts.AgentRequest{Kind: models.KindDayReport}); got != texts.FallbackBodies[models.KindDayReport] {
		t.Errorf("without the text: %q", got)
	}
}
