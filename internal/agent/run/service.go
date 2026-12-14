package run

import (
	"context"
	"encoding/json"
	"fmt"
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
	TasksBase    string
	PomodoroBase string
	Now          func() time.Time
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

func (s *Service) ask(ctx context.Context, run *trace.Run, req openrouter.ChatRequest) (openrouter.Message, error) {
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
	run.React(react.ModelStep(req, msg, err, started))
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
			s.send(contracts.TgOutgoing{CorrelationID: "typing-" + uuid.NewString(), ChatID: chatID, Action: contracts.ActionTyping})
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

func (s *Service) sendText(chatID int64, text string) {
	s.send(contracts.TgOutgoing{CorrelationID: "dlg-" + uuid.NewString(), ChatID: chatID, Text: text})
}

func (s *Service) send(msg contracts.TgOutgoing) {
	b, err := json.Marshal(msg)
	if err != nil {
		s.Log.Error("marshal tg outgoing", zap.Error(err))
		return
	}
	if err := s.Prod.Send(kafkax.TopicTgOutgoing, fmt.Sprint(msg.ChatID), b); err != nil {
		s.Log.Error("отправка в tg-outgoing", zap.Error(err))
	}
}
