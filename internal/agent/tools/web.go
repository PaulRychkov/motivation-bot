package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/printed"
)

const (
	pageShown      = 9000
	fragmentsMost  = 6
	fragmentRunes  = 700
	citedMost      = 6
	citedPatience  = 12 * time.Second
	figuresPrinted = " [страница открыта: эти числа на ней есть]"
	figuresAbsent  = " [страница открыта: на ней НЕТ %s]"
	printedInstead = " [страница открыта: на ней НЕТ %s, а есть: «%s»]"
	pageClosed     = " [страница не открылась: числа не проверены]"
)

type PageReader func(ctx context.Context, address string) (title, text string, err error)

type Web struct {
	Search func(ctx context.Context, query string) (string, error)
	Page   PageReader
}

func (w Web) Tools() *Static {
	to := NewStatic()
	to.Add("web_search",
		"Найти в интернете: калорийность и состав товара или блюда из меню, цены, адреса, новости, факты, способы сделать, научные данные. Вернёт найденное с адресами страниц; числа уже сверены с самими страницами, итог сверки стоит в скобках у строки. Ищи до ответа всегда, когда факт не из данных Павла и может быть неточным по памяти. Обычную еду без марки (курица, каша, пиво, компот) не ищи: её состав известен.",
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
			found, err := w.Search(ctx, strings.TrimSpace(in.Query))
			if err != nil {
				return "", err
			}
			return w.compared(ctx, found), nil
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

type cited struct {
	text   string
	opened bool
}

func (w Web) compared(ctx context.Context, found string) string {
	if w.Page == nil {
		return found
	}
	lines := strings.Split(found, "\n")
	pages := w.pagesOf(ctx, lines)
	for i, line := range lines {
		claims := printed.Claims(line)
		if len(claims) == 0 {
			continue
		}
		for _, address := range printed.Addresses(line) {
			if page, asked := pages[address]; asked {
				lines[i] = line + page.verdict(claims)
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (w Web) pagesOf(ctx context.Context, lines []string) map[string]cited {
	ctx, cancel := context.WithTimeout(ctx, citedPatience)
	defer cancel()
	var addresses []string
	asked := map[string]bool{}
	for _, line := range lines {
		if len(printed.Claims(line)) == 0 {
			continue
		}
		for _, address := range printed.Addresses(line) {
			if !asked[address] && len(addresses) < citedMost {
				asked[address], addresses = true, append(addresses, address)
			}
		}
	}
	read := make([]cited, len(addresses))
	var all sync.WaitGroup
	for i, address := range addresses {
		all.Add(1)
		go func() {
			defer all.Done()
			title, text, err := w.Page(ctx, address)
			read[i] = cited{text: title + " " + text, opened: err == nil && strings.TrimSpace(text) != ""}
		}()
	}
	all.Wait()
	out := make(map[string]cited, len(addresses))
	for i, address := range addresses {
		out[address] = read[i]
	}
	return out
}

func (c cited) verdict(claims []printed.Figure) string {
	if !c.opened {
		return pageClosed
	}
	missing := printed.Missing(claims, c.text)
	if len(missing) == 0 {
		return figuresPrinted
	}
	names := make([]string, len(missing))
	for i, m := range missing {
		names[i] = strings.TrimSpace(m.Text + " " + m.Unit)
	}
	if places := printed.Beside(c.text, missing); len(places) > 0 {
		return fmt.Sprintf(printedInstead, strings.Join(names, ", "), strings.Join(places, "» · «"))
	}
	return fmt.Sprintf(figuresAbsent, strings.Join(names, ", "))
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
