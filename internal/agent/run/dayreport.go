package run

import (
	"context"
	"encoding/json"
	"strings"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/verify"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var justificationPrefixes = []string{"обоснование:", "обоснование —", "оценка:"}

type dayReportPieces struct {
	Title         string
	Justification string
	Facts         string
	Insights      string
	LLMInput      map[string]any
}

func parseDayReportPieces(reqCtx map[string]any) dayReportPieces {
	report, _ := reqCtx["report"].(map[string]any)
	if report == nil {
		return dayReportPieces{}
	}
	text := func(key string) string {
		s, _ := report[key].(string)
		return strings.TrimSpace(s)
	}
	pieces := dayReportPieces{
		Title:         text("title"),
		Justification: text("justification"),
		Facts:         text("facts_text"),
		Insights:      text("insights_text"),
		LLMInput: map[string]any{
			"title":       report["title"],
			"facts_text":  report["facts_text"],
			"score":       report["score"],
			"score_parts": report["score_parts"],
			"metrics":     report["metrics"],
			"missing":     report["missing"],
			"tone":        reqCtx["tone"],
		},
	}
	if persona, ok := reqCtx["persona"]; ok {
		pieces.LLMInput["persona"] = persona
	}
	return pieces
}

func (p dayReportPieces) fallback() string {
	if p.Facts == "" {
		return ""
	}
	return logic.ComposeDayReport(p.Title, p.Justification, p.Facts, p.Insights)
}

func (s *Service) generateDayReport(ctx context.Context, req contracts.AgentRequest, run *trace.Run) string {
	pieces := parseDayReportPieces(req.Context)
	fallback := pieces.fallback()
	if fallback == "" {
		return s.Prompts.Get("fallback_day_report")
	}
	payload, err := json.Marshal(pieces.LLMInput)
	if err != nil {
		return fallback
	}
	msg, err := s.ask(ctx, run, openrouter.ChatRequest{
		Temperature: openrouter.Float(0.2),
		Messages: []openrouter.Message{
			{Role: "system", Content: s.Prompts.Get("day_report")},
			{Role: "user", Content: string(payload)},
		},
	})
	if err != nil {
		s.Log.Warn("LLM недоступен для отчёта о дне, детерминированный текст", zap.Error(err))
		return fallback
	}
	justification, analysis := splitDayReportAnswer(msg.Content)
	if justification == "" {
		s.Log.Warn("LLM вернул пустой разбор отчёта о дне, детерминированный текст")
		return fallback
	}
	if unknown := verify.Gather(string(payload), pieces.Insights).Unknown(aboutTheDay(justification, analysis)); len(unknown) > 0 {
		run.Step(models.AgentStep{Kind: models.StepCheck, Name: "сверка с данными", Input: msg.Content, Output: "В отчёте нет: " + strings.Join(unknown, ", "), StartedAt: s.now().UTC()})
		return fallback
	}
	if analysis == "" {
		analysis = pieces.Insights
	}
	return logic.ComposeDayReport(pieces.Title, justification, pieces.Facts, analysis)
}

func aboutTheDay(justification, analysis string) string {
	lines := []string{justification}
	for _, line := range strings.Split(analysis, "\n") {
		if !strings.HasPrefix(line, "Завтра") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func splitDayReportAnswer(answer string) (string, string) {
	var lines []string
	for _, raw := range strings.Split(answer, "\n") {
		line := cleanAnswerLine(raw)
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "", ""
	}
	justification := lines[0]
	lower := strings.ToLower(justification)
	for _, prefix := range justificationPrefixes {
		if strings.HasPrefix(lower, prefix) {
			justification = strings.TrimSpace(justification[len(prefix):])
			break
		}
	}
	justification = strings.TrimRight(justification, " .")
	return justification, strings.Join(lines[1:], "\n")
}

func cleanAnswerLine(raw string) string {
	line := strings.TrimSpace(strings.ReplaceAll(raw, "**", ""))
	line = strings.TrimLeft(line, "#>-*• ")
	if i := strings.IndexAny(line, ".)"); i > 0 && i <= 2 && isDigits(line[:i]) {
		line = strings.TrimSpace(line[i+1:])
	}
	return strings.TrimSpace(line)
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
