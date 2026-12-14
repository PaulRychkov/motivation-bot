package trace

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const callTimeout = 10 * time.Second

type Core interface {
	StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error)
	AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) error
	FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) error
}

type Run struct {
	ctx  context.Context
	core Core
	log  *zap.Logger
	id   *uuid.UUID
}

func Start(ctx context.Context, core Core, log *zap.Logger, run models.AgentRun) *Run {
	r := &Run{ctx: context.WithoutCancel(ctx), core: core, log: log}
	call, cancel := context.WithTimeout(r.ctx, callTimeout)
	defer cancel()
	started, err := core.StartRun(call, run)
	if err != nil {
		log.Warn("прогон не записан", zap.String("kind", run.Kind), zap.Error(err))
		return r
	}
	r.id = &started.ID
	return r
}

func (r *Run) ID() *uuid.UUID { return r.id }

func (r *Run) Step(step models.AgentStep) {
	if r.id == nil {
		return
	}
	call, cancel := context.WithTimeout(r.ctx, callTimeout)
	defer cancel()
	if err := r.core.AddStep(call, *r.id, step); err != nil {
		r.log.Warn("шаг прогона не записан", zap.String("kind", step.Kind), zap.Error(err))
	}
}

func (r *Run) React(step react.Step) { r.Step(FromReact(step)) }

func (r *Run) Log(name, output string) {
	r.Step(models.AgentStep{Kind: models.StepLog, Name: name, Output: output, StartedAt: time.Now().UTC()})
}

func (r *Run) Finish(status, result string) {
	if r.id == nil {
		return
	}
	call, cancel := context.WithTimeout(r.ctx, callTimeout)
	defer cancel()
	if err := r.core.FinishRun(call, *r.id, models.RunFinish{Status: status, Result: result}); err != nil {
		r.log.Warn("итог прогона не записан", zap.Error(err))
	}
}

func Tokens(u openrouter.Usage) models.Tokens {
	return models.Tokens{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, CachedTokens: u.CachedTokens, CostUSD: u.CostUSD}
}

func FromReact(s react.Step) models.AgentStep {
	out := models.AgentStep{
		Kind: s.Kind, Name: s.Name, Input: s.Input, Output: s.Output, Thinking: s.Thinking, Error: s.Error,
		Tokens: Tokens(s.Usage), StartedAt: s.Started.UTC(), DurationMs: int(s.Took.Milliseconds()),
	}
	if s.Kind == react.StepTool && s.Name == skills.OpenTool {
		var in struct {
			Name string `json:"name"`
		}
		if json.Unmarshal([]byte(s.Input), &in) == nil && in.Name != "" {
			out.Kind, out.Name = models.StepSkill, in.Name
		}
	}
	if s.Kind == react.StepModel && len(s.Calls) > 0 {
		out.Output = strings.TrimSpace(out.Output + "\n→ " + strings.Join(s.Calls, ", "))
	}
	return out
}
