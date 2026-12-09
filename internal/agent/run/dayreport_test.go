package run

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

type fakeLLM struct {
	reply string
	err   error
	got   openrouter.ChatRequest
}

func (f *fakeLLM) Chat(_ context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	f.got = in
	return openrouter.Message{Role: "assistant", Content: f.reply}, f.err
}

func dayReportService(t *testing.T, llm *fakeLLM) *Service {
	t.Helper()
	return &Service{
		Cfg:     config.Config{LLMModel: "z-ai/glm-5.3-flash", LLMTimeoutSec: 5, LLMMaxTokens: 4096},
		Log:     zap.NewNop(),
		LLM:     llm,
		Prompts: prompts.New(t.TempDir(), nil, Fallbacks),
	}
}

func dayReportRequest() contracts.AgentRequest {
	return contracts.AgentRequest{
		CorrelationID: "iv-1",
		Kind:          models.KindDayReport,
		Context: map[string]any{
			"tone": "neutral",
			"report": map[string]any{
				"title":         "Итог дня, чт 10.12 (06:00–22:00): 6,6/10",
				"justification": "продуктивно 4 ч из цели 6 ч",
				"facts_text":    "Время по видам (16 ч):\n• продуктивно — 4 ч (25%)",
				"insights_text": "Хорошо: спорт 1 ч 10 мин.\nПлохо: отвлечения 2 ч.\nЗавтра: зал.",
				"score":         6.6,
			},
		},
	}
}

func TestGenerateDayReportWithLLM(t *testing.T) {
	llm := &fakeLLM{reply: "1. **Обоснование:** работы больше половины цели, но YouTube съел 2 часа.\n\n2. Хорошо: фокус 1 ч 20 мин.\n3. Плохо: YouTube 2 ч.\n4. Завтра: телефон в другой комнате до 12:00."}
	svc := dayReportService(t, llm)
	out := svc.generateInterventionText(context.Background(), dayReportRequest(), "neutral")
	wantHead := "Итог дня, чт 10.12 (06:00–22:00): 6,6/10 — работы больше половины цели, но YouTube съел 2 часа\n\nВремя по видам (16 ч):"
	if !strings.HasPrefix(out, wantHead) {
		t.Fatalf("заголовок кода + обоснование LLM + факты кода:\n%s", out)
	}
	if !strings.HasSuffix(out, "Хорошо: фокус 1 ч 20 мин.\nПлохо: YouTube 2 ч.\nЗавтра: телефон в другой комнате до 12:00.") {
		t.Errorf("разбор LLM идёт после фактов:\n%s", out)
	}
	if llm.got.Model != "z-ai/glm-5.3-flash" {
		t.Errorf("модель берётся из конфига: %s", llm.got.Model)
	}
	payload := llm.got.Messages[len(llm.got.Messages)-1].Content
	if !strings.Contains(payload, "facts_text") || strings.Contains(payload, "insights_text") || strings.Contains(payload, "Завтра: зал") {
		t.Errorf("LLM получает факты, но не готовые выводы: %s", payload)
	}
}

func TestGenerateDayReportFallbacks(t *testing.T) {
	req := dayReportRequest()
	deterministic := logic.ComposeDayReport(
		"Итог дня, чт 10.12 (06:00–22:00): 6,6/10", "продуктивно 4 ч из цели 6 ч",
		"Время по видам (16 ч):\n• продуктивно — 4 ч (25%)", "Хорошо: спорт 1 ч 10 мин.\nПлохо: отвлечения 2 ч.\nЗавтра: зал.")

	out := dayReportService(t, &fakeLLM{err: errors.New("402")}).generateInterventionText(context.Background(), req, "neutral")
	if out != deterministic {
		t.Errorf("при сбое LLM уходит детерминированный текст из фактов:\n%s", out)
	}
	out = dayReportService(t, &fakeLLM{reply: "  \n```\n"}).generateInterventionText(context.Background(), req, "neutral")
	if out != deterministic {
		t.Errorf("пустой ответ LLM тоже даёт детерминированный текст:\n%s", out)
	}
	out = dayReportService(t, &fakeLLM{reply: "Сильный объём, но много YouTube."}).generateInterventionText(context.Background(), req, "neutral")
	if !strings.Contains(out, "— Сильный объём, но много YouTube") || !strings.HasSuffix(out, "Завтра: зал.") {
		t.Errorf("одна строка от LLM — обоснование, выводы берутся из кода:\n%s", out)
	}
	empty := contracts.AgentRequest{CorrelationID: "iv-2", Kind: models.KindDayReport, Context: map[string]any{}}
	out = dayReportService(t, &fakeLLM{reply: "x"}).generateInterventionText(context.Background(), empty, "neutral")
	if out != texts.FallbackBodies[models.KindDayReport] {
		t.Errorf("без фактов — общий фолбэк отчёта: %q", out)
	}
}

func TestSplitDayReportAnswer(t *testing.T) {
	j, rest := splitDayReportAnswer("# Обоснование: много фокуса.\n- Хорошо: зал\n* Плохо: игры\n4) Завтра: без игр")
	if j != "много фокуса" || rest != "Хорошо: зал\nПлохо: игры\nЗавтра: без игр" {
		t.Errorf("разбор ответа: %q / %q", j, rest)
	}
	if j, rest := splitDayReportAnswer(""); j != "" || rest != "" {
		t.Errorf("пустой ответ: %q / %q", j, rest)
	}
}
