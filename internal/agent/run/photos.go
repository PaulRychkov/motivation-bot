package run

import (
	"context"
	"encoding/base64"
	"strings"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

func (s *Service) describePhotos(ctx context.Context, run *trace.Run, upd contracts.TgUpdate) string {
	var images []string
	for _, id := range upd.Attachments {
		mime, body, err := s.Core.Attachment(ctx, id)
		if err != nil {
			s.Log.Warn("фото недоступно", zap.String("id", id), zap.Error(err))
			continue
		}
		images = append(images, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(body))
	}
	if len(images) == 0 {
		return ""
	}
	ask := "Разбери фото."
	if upd.Text != "" {
		ask = "Подпись к фото: " + upd.Text
	}
	msg, err := s.ask(ctx, run, openrouter.ChatRequest{
		Model:       s.Cfg.LLMVisionModel,
		Temperature: openrouter.Float(0.1),
		Messages: []openrouter.Message{
			{Role: "system", Content: s.Prompts.Get("photo")},
			{Role: "user", Content: ask, Images: images},
		},
	})
	if err != nil || strings.TrimSpace(msg.Content) == "" {
		s.Log.Warn("фото не разобрано", zap.Error(err))
		return "\n[фото разобрать не удалось]"
	}
	return "\n[на фото: " + strings.TrimSpace(msg.Content) + "]"
}
