package run

import (
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

const dayReportText = "text"

func (s *Service) dayReportMessage(req contracts.AgentRequest) string {
	text, _ := req.Context[dayReportText].(string)
	if text = strings.TrimSpace(text); text != "" {
		return text
	}
	return s.Prompts.Get("fallback_day_report")
}
