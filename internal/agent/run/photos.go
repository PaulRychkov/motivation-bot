package run

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/pace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	visionPerMinute   = 5
	photoRef          = 8
	visionTemperature = 0.1
	wholePhoto        = "Разбери это фото."
	photoQuestion     = "Разбери это фото. Особенно важно: "
	photoUnread       = "Фото разобрать не получилось: "
)

var (
	visionPace   = pace.New(visionPerMinute, time.Minute)
	errBlankLook = errors.New("модель ничего не написала о фото")
)

func (s *Service) look(ctx context.Context, run *trace.Run, id, question string) (string, error) {
	mime, body, err := s.Core.Attachment(ctx, id)
	if err != nil {
		return "", fmt.Errorf("файл фото недоступен: %w", err)
	}
	if err := visionPace.Wait(ctx); err != nil {
		return "", err
	}
	ask := openrouter.Message{Role: models.RoleUser, Content: wholePhoto, Images: []string{"data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body)}}
	if question = strings.TrimSpace(question); question != "" {
		ask.Content = photoQuestion + question
	}
	msg, err := s.ask(ctx, run, worklog.PurposePhoto, openrouter.ChatRequest{
		Model: s.Cfg.LLMVisionModel, Temperature: openrouter.Float(visionTemperature),
		Messages: []openrouter.Message{{Role: "system", Content: s.Prompts.Get("photo")}, ask},
	})
	if err != nil {
		return "", errors.New(worklog.LLMError(err.Error()))
	}
	if text := strings.TrimSpace(msg.Content); text != "" {
		return text, nil
	}
	return "", errBlankLook
}

type photoRequest struct {
	Photo    string `json:"photo"`
	Question string `json:"question,omitempty"`
}

func looked(calls []models.ToolCall, photo string) bool {
	return slices.ContainsFunc(calls, func(c models.ToolCall) bool {
		var in photoRequest
		return c.Tool == transcript.PhotoTool && !c.Failed && json.Unmarshal([]byte(c.Input), &in) == nil && in.Photo != "" && strings.HasPrefix(photo, in.Photo)
	})
}

func (s *Service) lookAtNew(ctx context.Context, a *attempt) {
	caption := strings.TrimSpace(strings.Join(a.order.Said, "\n"))
	var fresh []string
	for _, id := range a.order.Attachments {
		if !looked(a.order.Calls, id) && !slices.Contains(fresh, id) {
			fresh = append(fresh, id)
		}
	}
	calls := make([]models.ToolCall, len(fresh))
	var wait sync.WaitGroup
	for i, id := range fresh {
		wait.Go(func() {
			input, _ := json.Marshal(photoRequest{Photo: id[:min(len(id), photoRef)], Question: caption})
			call := models.ToolCall{Tool: transcript.PhotoTool, Input: string(input), Read: true, At: s.now().UTC().Add(time.Duration(i) * time.Microsecond)}
			text, err := s.look(ctx, a.run, id, caption)
			if call.Output = text; err != nil {
				s.Log.Warn("фото не разобрано", zap.String("id", id), zap.Error(err))
				call.Failed, call.Output = true, photoUnread+err.Error()
			}
			calls[i] = call
		})
	}
	wait.Wait()
	if len(calls) > 0 {
		a.order.Calls = append(a.order.Calls, calls...)
		s.keep(context.WithoutCancel(ctx), a)
	}
}

func seenOnPhotos(calls []models.ToolCall) string {
	var out []string
	for _, c := range calls {
		if c.Tool == transcript.PhotoTool && !c.Failed {
			out = append(out, c.Output)
		}
	}
	return strings.Join(out, "\n\n")
}

func photosIn(history []models.DialogMessage, attached []string) []string {
	out := slices.Clone(attached)
	for i := len(history) - 1; i >= 0; i-- {
		for _, id := range history[i].AttachmentIDs() {
			if !slices.Contains(out, id.String()) {
				out = append(out, id.String())
			}
		}
	}
	return out
}
