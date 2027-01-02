package run

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	photoCaption      = "Разбери это фото целиком, всё видимое, а не только то, о чём подпись. Подпись Павла к нему: "
	photoUnread       = "Фото разобрать не получилось: "
	seenTogether      = "Разобрано одним взглядом вместе с фото #%s: описание там."
)

var (
	visionPace   = pace.New(visionPerMinute, time.Minute)
	errBlankLook = errors.New("модель ничего не написала о фото")
)

func asking(lead, said string) string {
	if said = strings.TrimSpace(said); said != "" {
		return lead + said
	}
	return wholePhoto
}

func (s *Service) look(ctx context.Context, run *trace.Run, request string, ids ...string) (string, error) {
	images := make([]string, len(ids))
	for i, id := range ids {
		mime, body, err := s.Core.Attachment(ctx, id)
		if err != nil {
			return "", fmt.Errorf("файл фото недоступен: %w", err)
		}
		images[i] = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body)
	}
	if err := visionPace.Wait(ctx); err != nil {
		return "", err
	}
	ask := openrouter.Message{Role: models.RoleUser, Content: request, Images: images}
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
	if len(fresh) == 0 {
		return
	}
	text, err := s.look(ctx, a.run, asking(photoCaption, caption), fresh...)
	if err != nil {
		s.Log.Warn("фото не разобрано", zap.Strings("ids", fresh), zap.Error(err))
	}
	for i, id := range fresh {
		input, _ := json.Marshal(photoRequest{Photo: photoNumber(id), Question: caption})
		call := models.ToolCall{Tool: transcript.PhotoTool, Input: string(input), Output: text, Read: true, At: s.now().UTC().Add(time.Duration(i) * time.Microsecond)}
		switch {
		case err != nil:
			call.Failed, call.Output = true, photoUnread+err.Error()
		case i > 0:
			call.Output = fmt.Sprintf(seenTogether, photoNumber(fresh[0]))
		}
		a.order.Calls = append(a.order.Calls, call)
	}
	s.keep(context.WithoutCancel(ctx), a)
}

func photoNumber(id string) string { return id[:min(len(id), photoRef)] }

func (a *attempt) seenPhotos(asked string, before []models.ToolCall) string {
	if seen := seenOnPhotos(a.order.Calls); seen != "" || !aboutPhotos.MatchString(asked) {
		return seen
	}
	return seenOnPhotos(slices.DeleteFunc(slices.Clone(before), func(c models.ToolCall) bool { return a.order.CreatedAt.Sub(c.At) > saidBefore }))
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
