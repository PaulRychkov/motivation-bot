package run

import (
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/helper"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
)

func (s *Service) helper(a *attempt, at hours) *helper.Helper {
	return &helper.Helper{
		Config: helper.Config{
			Model: s.Cfg.LLMHelperModel, Steps: s.Cfg.HelperMaxSteps,
			Timeout: time.Duration(s.Cfg.HelperTimeoutSec) * time.Second, MaxTokens: s.Cfg.HelperMaxTokens,
			TokenBudget: s.Cfg.HelperTokenBudget, Calls: s.Cfg.HelperCalls,
		},
		LLM:    s.LLM,
		Prompt: s.Prompts.Get("helper"),
		Read:   tools.NewCombined(s.dialogSources(a.chatID, at)...),
		Step:   helperStep(a.run),
		Now:    at.now,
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
