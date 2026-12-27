package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
)

type Look func(ctx context.Context, photo, question string) (string, error)

func NewPhotoTool(photos []string, look Look) *Static {
	to := NewStatic()
	to.Add(transcript.PhotoTool,
		"Посмотреть фото из переписки: любое, в том числе старое, его номер стоит в метке сообщения («фото #1a2b3c4d»). Вернёт, что на нём: еда и порции, весь текст и числа с этикетки или экрана. Новые фото уже разобраны, снова смотри, когда нужна подробность, которой в разборе нет.",
		obj(map[string]any{
			"photo":    prop("string", "номер фото"),
			"question": prop("string", "что именно нужно узнать"),
		}, "photo"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Photo    string `json:"photo"`
				Question string `json:"question"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			ref := strings.ToLower(strings.Trim(strings.TrimSpace(in.Photo), "#№"))
			if len(ref) < refLeast {
				return "", errors.New("нужен номер фото из метки сообщения")
			}
			for _, id := range photos {
				if strings.HasPrefix(id, ref) {
					return look(ctx, id, in.Question)
				}
			}
			if len(photos) == 0 {
				return "", errors.New("фото в переписке нет")
			}
			return "", fmt.Errorf("фото #%s в переписке нет, есть: %s", ref, strings.Join(shortened(photos), ", "))
		})
	return to
}

func shortened(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = shortID(id)
	}
	return out
}
