package trace

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	callTimeout = 10 * time.Second
	retryFirst  = time.Second
	retryMax    = 30 * time.Second
	retryFor    = 10 * time.Minute
)

type Core interface {
	StartRun(ctx context.Context, run models.AgentRun) (models.AgentRun, error)
	AddStep(ctx context.Context, runID uuid.UUID, step models.AgentStep) error
	FinishRun(ctx context.Context, runID uuid.UUID, in models.RunFinish) error
}

type Tracer struct {
	First time.Duration
	Max   time.Duration
	For   time.Duration

	core    Core
	log     *zap.Logger
	pending sync.WaitGroup
	stopped chan struct{}
	once    sync.Once
}

func New(core Core, log *zap.Logger) *Tracer {
	return &Tracer{First: retryFirst, Max: retryMax, For: retryFor, core: core, log: log, stopped: make(chan struct{})}
}

func (t *Tracer) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		t.pending.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *Tracer) Close() {
	t.once.Do(func() { close(t.stopped) })
}

type job struct {
	what string
	do   func(ctx context.Context) error
}

type Run struct {
	tracer *Tracer
	id     uuid.UUID

	mu    sync.Mutex
	queue []job
	busy  bool
	dead  bool
}

func (t *Tracer) Start(run models.AgentRun) *Run {
	r := &Run{tracer: t, id: uuid.New()}
	run.ID = r.id
	if run.StartedAt.IsZero() {
		run.StartedAt = time.Now().UTC()
	}
	r.enqueue(job{what: "прогон", do: func(call context.Context) error {
		_, err := t.core.StartRun(call, run)
		return err
	}})
	return r
}

func (t *Tracer) Record(run models.AgentRun, finish models.RunFinish, steps ...models.AgentStep) uuid.UUID {
	r := t.Start(run)
	for _, step := range steps {
		r.Step(step)
	}
	r.Complete(finish)
	return r.id
}

func (r *Run) ID() *uuid.UUID { return &r.id }

func (r *Run) Step(step models.AgentStep) {
	if step.ID == uuid.Nil {
		step.ID = uuid.New()
	}
	if step.StartedAt.IsZero() {
		step.StartedAt = time.Now().UTC()
	}
	r.enqueue(job{what: "шаг прогона", do: func(call context.Context) error {
		return r.tracer.core.AddStep(call, r.id, step)
	}})
}

func (r *Run) React(step react.Step) { r.Step(FromReact(step)) }

func (r *Run) Log(title, summary, output string) {
	r.Step(models.AgentStep{Kind: models.StepLog, Title: title, Summary: summary, Output: output, StartedAt: time.Now().UTC()})
}

func (r *Run) Finish(status, result string) {
	r.Complete(models.RunFinish{Status: status, Result: result})
}

func (r *Run) Complete(finish models.RunFinish) {
	r.enqueue(job{what: "итог прогона", do: func(call context.Context) error {
		return r.tracer.core.FinishRun(call, r.id, finish)
	}})
}

func (r *Run) enqueue(j job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dead {
		return
	}
	r.queue = append(r.queue, j)
	if r.busy {
		return
	}
	r.busy = true
	r.tracer.pending.Add(1)
	go r.drain()
}

func (r *Run) drain() {
	defer r.tracer.pending.Done()
	for {
		r.mu.Lock()
		if len(r.queue) == 0 {
			r.busy = false
			r.mu.Unlock()
			return
		}
		next := r.queue[0]
		r.queue = r.queue[1:]
		r.mu.Unlock()
		if !r.tracer.deliver(next) && next.what == "прогон" {
			r.mu.Lock()
			r.dead, r.queue = true, nil
			r.mu.Unlock()
		}
	}
}

func (t *Tracer) deliver(j job) bool {
	give := time.Now().Add(t.For)
	delay := t.First
	for {
		call, cancel := context.WithTimeout(context.Background(), callTimeout)
		err := j.do(call)
		cancel()
		if err == nil {
			return true
		}
		if time.Now().Add(delay).After(give) {
			t.log.Warn("запись трассы не удалась, шаг потерян", zap.String("что", j.what), zap.Error(err))
			return false
		}
		select {
		case <-t.stopped:
			return false
		case <-time.After(delay):
		}
		delay = min(delay*2, t.Max)
	}
}

func Tokens(u openrouter.Usage) models.Tokens {
	return models.Tokens{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, CachedTokens: u.CachedTokens, ReasoningTokens: u.ReasoningTokens, CostUSD: u.CostUSD}
}

func workCalls(calls []openrouter.ToolCall) []worklog.Call {
	out := make([]worklog.Call, 0, len(calls))
	for _, c := range calls {
		out = append(out, worklog.Call{Name: c.Function.Name, Args: c.Function.Arguments})
	}
	return out
}

func FromReact(s react.Step) models.AgentStep {
	out := models.AgentStep{
		Kind: s.Kind, Name: s.Name, Title: s.Title, Summary: s.Summary, Model: s.Model, Attempts: s.Attempts,
		Input: s.Input, Output: s.Output, Thinking: s.Thinking, Error: s.Error, Truncated: s.Truncated,
		Tokens: Tokens(s.Usage), StartedAt: s.Started.UTC(), DurationMs: int(s.Took.Milliseconds()),
	}
	switch s.Kind {
	case react.StepTool:
		fromTool(&out, s)
	case react.StepModel:
		calls := workCalls(s.Calls)
		title, summary, reason := worklog.Model(s.Purpose, calls, s.Output, s.Error)
		out.Title, out.Summary, out.Error, out.RawError = title, summary, reason, s.Error
		out.Response = models.PackFields(worklog.CallFields(calls))
	}
	return out
}

func fromTool(out *models.AgentStep, s react.Step) {
	entry := worklog.Tool(s.Name, s.Input, s.Output, s.Error)
	out.Title, out.Summary, out.Error, out.RawError = entry.Title, entry.Summary, entry.Error, s.Error
	out.Request, out.Response, out.SideEffect = models.PackFields(entry.Request), models.PackFields(entry.Response), entry.SideEffect
	if s.Name != skills.OpenTool {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(s.Input), &in) == nil && in.Name != "" {
		out.Kind, out.Name = models.StepSkill, in.Name
	}
}
