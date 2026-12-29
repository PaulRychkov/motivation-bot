package run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/agent/trace"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	searchTool        = "vercel:parallel_search"
	searchMode        = "fast"
	searchTemperature = 0.0
	searchTokens      = 4000
	searchTries       = 2
)

var errNothingFound = errors.New("поиск ничего не вернул")

type pageReader interface {
	Page(ctx context.Context, address string) (title, text string, err error)
}

func (s *Service) search(ctx context.Context, run *trace.Run, at hours, query string) (string, error) {
	matter := fmt.Sprintf("Сегодня %s, часовой пояс человека %s.\n\nНайди: %s", at.now().Format(isoDay), at.now().Location(), query)
	err := errNothingFound
	for range searchTries {
		var msg openrouter.Message
		msg, err = s.ask(ctx, run, worklog.PurposeSearch, openrouter.ChatRequest{
			Model: cmp.Or(s.Cfg.LLMHelperModel, s.Cfg.LLMModel), Temperature: openrouter.Float(searchTemperature), MaxTokens: searchTokens,
			Messages: []openrouter.Message{{Role: "system", Content: s.Prompts.Get("web_search")}, {Role: models.RoleUser, Content: matter}},
			Tools:    []openrouter.Tool{openrouter.ServerTool(searchTool, map[string]any{"mode": searchMode})},
		})
		if err == nil {
			if text := strings.TrimSpace(msg.Content); text != "" {
				return text, nil
			}
			err = errNothingFound
		}
	}
	if errors.Is(err, errNothingFound) {
		return "", err
	}
	return "", errors.New(worklog.LLMError(err.Error()))
}

func (s *Service) web(run *trace.Run, at hours) *tools.Static {
	return tools.Web{Page: s.page(), Search: func(ctx context.Context, query string) (string, error) { return s.search(ctx, run, at, query) }}.Tools()
}

func (s *Service) page() tools.PageReader {
	if pages, ok := s.Brands.(pageReader); ok {
		return pages.Page
	}
	return nil
}
