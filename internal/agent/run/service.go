package run

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const typingEvery = 4 * time.Second

type Service struct {
	Cfg          config.Config
	Log          *zap.Logger
	Core         *coreclient.Client
	Prod         kafkax.Sender
	Engine       *react.Engine
	LLM          react.LLM
	Prompts      *prompts.Store
	Skills       *skills.Library
	Knowledge    *tools.Knowledge
	Research     *tools.Research
	Brands       tools.Brands
	TasksBase    string
	PomodoroBase string
	Now          func() time.Time
	Patience     time.Duration

	traceOnce sync.Once
	tracing   *trace.Tracer

	lanes     lanes
	startOnce sync.Once
	life      context.Context
	stop      context.CancelFunc
}

func (s *Service) tracer() *trace.Tracer {
	s.traceOnce.Do(func() {
		if s.tracing == nil {
			s.tracing = trace.New(s.Core, s.Log)
		}
	})
	return s.tracing
}

func (s *Service) start() {
	s.startOnce.Do(func() { s.life, s.stop = context.WithCancel(context.Background()) })
}

func (s *Service) Flush(ctx context.Context) error {
	if err := s.lanes.wait(ctx); err != nil {
		return err
	}
	return s.tracer().Wait(ctx)
}

func (s *Service) Close(ctx context.Context) error {
	s.start()
	s.stop()
	err := s.Flush(ctx)
	s.tracer().Close()
	return err
}

func (s *Service) HandleMessage(ctx context.Context, topic string, _, value []byte) error {
	switch topic {
	case kafkax.TopicTgUpdates:
		return s.handleUpdate(ctx, value)
	case kafkax.TopicAgentRequests:
		return s.handleAgentRequest(ctx, value)
	}
	return nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func location(timezone string) *time.Location {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

func (s *Service) clockIn(timezone string) tools.Clock {
	loc := location(timezone)
	return func() time.Time { return s.now().In(loc) }
}

func (s *Service) ask(ctx context.Context, run *trace.Run, purpose string, req openrouter.ChatRequest) (openrouter.Message, error) {
	if req.Model == "" {
		req.Model = s.Cfg.LLMModel
	}
	if req.MaxTokens == 0 {
		req.MaxTokens = s.Cfg.LLMMaxTokens
	}
	callCtx, cancel := context.WithTimeout(ctx, time.Duration(s.Cfg.LLMTimeoutSec)*time.Second)
	defer cancel()
	started := time.Now()
	msg, err := s.LLM.Chat(callCtx, req)
	step := react.ModelStep(req, msg, err, started)
	step.Purpose = purpose
	run.React(step)
	return msg, err
}

func (s *Service) typing(ctx context.Context, chatID int64) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(typingEvery)
		defer t.Stop()
		for {
			s.out(contracts.TgOutgoing{CorrelationID: "typing-" + uuid.NewString(), ChatID: chatID, Action: contracts.ActionTyping})
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *Service) out(msg contracts.TgOutgoing) {
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg outgoing", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgOutgoing, fmt.Sprint(msg.ChatID), b); err != nil {
		s.Log.Error("отправка в tg-outgoing", zap.Error(err))
	}
}
