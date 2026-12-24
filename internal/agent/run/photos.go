package run

import (
	"context"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	visionPerMinute = 5
	visionCached    = 32
)

var (
	visionPace  = foodphoto.NewPacer(visionPerMinute, time.Minute)
	visionCache = &foodphoto.MemoryCache{Limit: visionCached}
	photoTables = sync.OnceValues(portion.DefaultTables)
)

func (s *Service) attachmentImages(ctx context.Context, attachments []string) []string {
	var images []string
	for _, id := range attachments {
		mime, body, err := s.Core.Attachment(ctx, id)
		if err != nil {
			s.Log.Warn("фото недоступно", zap.String("id", id), zap.Error(err))
			continue
		}
		images = append(images, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(body))
	}
	return images
}

func (s *Service) describePhotos(ctx context.Context, run *trace.Run, attachments []string, caption string) string {
	images := s.attachmentImages(ctx, attachments)
	if len(images) == 0 {
		return ""
	}
	tables, err := photoTables()
	if err != nil {
		s.Log.Warn("таблицы порций недоступны", zap.Error(err))
		return foodphoto.Failed
	}
	pipe := &foodphoto.Pipeline{
		Tables: tables,
		Ask: func(call context.Context, req openrouter.ChatRequest) (openrouter.Message, error) {
			return s.ask(call, run, worklog.PurposePhoto, req)
		},
		Model:  s.Cfg.LLMVisionModel,
		Prompt: s.Prompts.Get("photo"),
		Pace:   visionPace,
		Cache:  visionCache,
	}
	if s.TasksBase != "" {
		pipe.Catalogue = foodphoto.Catalogue{Tasks: tasksclient.New(s.TasksBase)}
	}
	out, err := pipe.Analyze(ctx, foodphoto.Input{
		Images:   images,
		Caption:  caption,
		Priority: foodphoto.Live,
		Waiting: func(queued int) {
			run.Log(worklog.PurposePhoto, fmt.Sprintf("в очереди к модели: %d", queued), "У модели лимит запросов в минуту, снимок разберётся, как только дойдёт очередь.")
		},
	})
	for _, problem := range out.Problems {
		s.Log.Warn("разбор фото", zap.String("проблема", problem))
	}
	if err != nil {
		s.Log.Warn("фото не разобрано", zap.Error(err))
		return foodphoto.Failed
	}
	text, blocks := pipe.Describe(ctx, out, len(images))
	foodphoto.Photos.Put(run.ID().String(), blocks)
	return text
}
