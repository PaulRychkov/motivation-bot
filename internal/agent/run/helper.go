package run

import (
	"context"
	"errors"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/helper"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
)

func (s *Service) helper(a *attempt, clock tools.Clock) *helper.Helper {
	return &helper.Helper{
		Config: helper.Config{
			Model: s.Cfg.LLMHelperModel, Vision: s.Cfg.LLMVisionModel, Steps: s.Cfg.HelperMaxSteps,
			Timeout: time.Duration(s.Cfg.HelperTimeoutSec) * time.Second, MaxTokens: s.Cfg.HelperMaxTokens,
			TokenBudget: s.Cfg.HelperTokenBudget, Calls: s.Cfg.HelperCalls,
		},
		LLM:    s.LLM,
		Prompt: s.Prompts.Get("helper"),
		Read:   tools.NewCombined(s.dialogSources(a.chatID, a.profile.Timezone)...),
		Photos: func(ctx context.Context) ([]string, error) {
			images := s.attachmentImages(ctx, a.order.Attachments)
			if len(images) == 0 {
				return nil, errors.New("фото в этом сообщении нет")
			}
			return images, visionPace.Wait(ctx, foodphoto.Live)
		},
		Step: helperStep(a.run),
		Now:  clock,
	}
}

func helperStep(run *trace.Run) func(react.Step) {
	return func(step react.Step) {
		if step.Kind == react.StepModel {
			step.Purpose = worklog.PurposeHelper
		}
		logged := trace.FromReact(step)
		if step.Kind == react.StepTool {
			logged.Title = worklog.PurposeHelper + ": " + logged.Title
		}
		run.Step(logged)
	}
}
