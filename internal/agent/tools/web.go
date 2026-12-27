package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	pageShown     = 9000
	fragmentsMost = 6
	fragmentRunes = 700
)

type Web struct {
	Search func(ctx context.Context, query string) (string, error)
	Page   func(ctx context.Context, address string) (title, text string, err error)
}

func (w Web) Tools() *Static {
	to := NewStatic()
	to.Add("web_search",
		"Найти в интернете: калорийность и состав товара или блюда из меню, цены, адреса, новости, факты, способы сделать, научные данные. Вернёт найденное с адресами страниц. Ищи до ответа всегда, когда факт не из данных Павла и может быть неточным по памяти.",
		obj(map[string]any{"query": prop("string", "что найти: одним запросом об одном, со всеми уточнениями — город, марка, год")}, "query"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Query) == "" {
				return "", errors.New("нужен query")
			}
			return w.Search(ctx, strings.TrimSpace(in.Query))
		})
	if w.Page == nil {
		return to
	}
	to.Add("open_page",
		"Открыть страницу или PDF по адресу и прочитать текст: из результатов web_search или из сообщения Павла.",
		obj(map[string]any{
			"url":  prop("string", "адрес страницы"),
			"find": prop("string", "слова, вокруг которых нужны места страницы; пусто — начало страницы"),
		}, "url"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				URL  string `json:"url"`
				Find string `json:"find"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			title, text, err := w.Page(ctx, strings.TrimSpace(in.URL))
			if err != nil {
				return "", fmt.Errorf("страница не открылась: %w", err)
			}
			return pageText(title, text, in.Find), nil
		})
	return to
}

func pageText(title, text, find string) string {
	head := ""
	if title != "" {
		head = "«" + title + "»\n"
	}
	runes := []rune(text)
	if len(runes) <= pageShown {
		return head + text
	}
	if parts := around(runes, find); parts != "" {
		return head + parts
	}
	return head + string(runes[:pageShown]) + "…\n(страница длиннее, нужное место ищи через find)"
}

func around(page []rune, find string) string {
	find = strings.ToLower(strings.TrimSpace(find))
	if find == "" {
		return ""
	}
	low, word := []rune(strings.ToLower(string(page))), []rune(find)
	if len(low) != len(page) {
		low = page
	}
	var parts []string
	for from := 0; from+len(word) <= len(low) && len(parts) < fragmentsMost; {
		if string(low[from:from+len(word)]) != find {
			from++
			continue
		}
		start, end := max(0, from-fragmentRunes), min(len(page), from+fragmentRunes)
		parts = append(parts, string(page[start:end]))
		from = end
	}
	return strings.Join(parts, "\n…\n")
}
