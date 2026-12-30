package brand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

const (
	searchToolType        = "vercel:parallel_search"
	searchToolMode        = "fast"
	searchTokens          = 3500
	openingsAtMost        = 24
	answerBytesAtMost     = 400 << 10
	productNotNamed       = "не уточнён"
	systemPromptForSearch = `Ты находишь в интернете пищевую ценность одного продукта конкретного бренда. Пользуйся инструментом поиска; первый запрос не дал страниц с пищевой ценностью — поищи ещё раз другими словами.
Правила:
1. Числа бери только со страниц из результатов поиска и копируй так, как они напечатаны. Никогда не считай, не пересчитывай, не округляй, не вспоминай числа по памяти и не угадывай.
2. Страница подходит, только если на ней напечатана пищевая ценность именно этого продукта этого бренда: сайт производителя, магазина или каталога. Страницы про другие продукты не включай.
3. Один товар в разных странах бывает разного состава. Главная страница — сайт самого производителя или сети для страны пользователя, в том числе таблица пищевой ценности в PDF: страну подсказывает его часовой пояс. Ищи её первой и, если она есть среди результатов, обязательно верни. Дальше — магазины его страны, потом страницы на языке, на котором он написал, и только потом остальные.
4. Если подходящих страниц нет, верни пустой список pages: это правильный ответ.
5. Продукт определяют слова пользователя. Бренд в запросе — догадка бота и может быть ошибочной: если по словам пользователя находится продукт другого производителя, бери его, а не продукт с похожим названием от бренда-догадки. Количество в миллилитрах или литрах значит жидкость: десерт или порошок той же марки — другой продукт.
6. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForSearch = `{"pages":[{"url":"","title":"","same_product":true,"variant":false,"maker":false,"local":false,"kcal":null,"protein":null,"fat":null,"carbs":null,"fiber":null,"strength":null,"per_g":null,"pack_g":null,"piece_g":null,"pieces":null,"quote":""}]}`
	pageFieldsForSearch   = `Поля страницы:
- url: адрес страницы из результатов поиска;
- title: заголовок страницы;
- same_product: true, только если на странице именно этот продукт этого бренда (тот же вкус и та же линейка);
- variant: true, если на странице другой вкус или фасовка той же линейки того же бренда, а нужного продукта нет; тогда same_product равен false;
- maker: true, если это сайт самого производителя этой марки или самой сети, а не магазин, каталог или справочник;
- local: true, если страница для страны пользователя;
- kcal, protein, fat, carbs, fiber: энергия в ккал, белки, жиры, углеводы и клетчатка в граммах, числа как напечатаны на странице, без пересчёта;
- strength: крепость в процентах объёма, как напечатана; только у спиртного, иначе null;
- per_g: на сколько граммов (или миллилитров) продукта напечатаны эти числа: 100, 50, 30; если числа даны на порцию, вес порции;
- pack_g: вес упаковки в граммах, а у блюда сети или кафе — вес порции из меню; piece_g: вес одной штуки, pieces: сколько штук в упаковке; только если напечатаны на странице, иначе null;
- quote: дословный фрагмент страницы с этими числами, с указанием, на сколько граммов они даны, и с весами, если они напечатаны.
Если ничего подходящего нет, pages пустой список.`
)

var (
	errUnreadable    = errors.New("ответ модели нельзя прочитать")
	errEmptyAnswer   = errors.New("модель вернула пустой ответ")
	errModelNotWired = errors.New("не задана модель для поиска")
)

func searchRequest(model string, q Query) openrouter.ChatRequest {
	return openrouter.ChatRequest{
		Model: model,
		Messages: []openrouter.Message{
			{Role: "system", Content: systemPromptForSearch},
			{Role: "user", Content: searchPrompt(q)},
		},
		Tools:     []openrouter.Tool{openrouter.ServerTool(searchToolType, map[string]any{"mode": searchToolMode})},
		MaxTokens: searchTokens,
	}
}

func searchPrompt(q Query) string {
	return "Найди пищевую ценность продукта. Верни до 4 страниц с разных сайтов из результатов поиска.\n\n" + q.described() +
		"\nФормат ответа:\n" + answerFormatForSearch + "\n\n" + pageFieldsForSearch
}

func (q Query) whereabouts() string {
	if q.Place == "" {
		return ""
	}
	return "Часовой пояс пользователя: " + q.Place + "\n"
}

func (f *Finder) ask(ctx context.Context, q Query) ([]claim, error) {
	if f.LLM == nil {
		return nil, errModelNotWired
	}
	return f.chat(ctx, searchRequest(f.Model, q))
}

func (f *Finder) chat(ctx context.Context, request openrouter.ChatRequest) ([]claim, error) {
	ctx, cancel := context.WithTimeout(ctx, f.searchTimeout())
	defer cancel()
	reply, err := f.LLM.Chat(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("поиск по интернету: %w", err)
	}
	if strings.TrimSpace(reply.Content) == "" {
		return nil, errEmptyAnswer
	}
	return parseAnswer(reply.Content)
}

type pageList struct {
	given  bool
	claims []claim
}

func (l *pageList) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &l.claims) == nil {
		l.given = true
	}
	return nil
}

type answerBody struct {
	Pages    pageList `json:"pages"`
	Products []struct {
		Pages pageList `json:"pages"`
	} `json:"products"`
}

func (b answerBody) pages() pageList {
	if !b.Pages.given && len(b.Products) > 0 {
		return b.Products[0].Pages
	}
	return b.Pages
}

func parseAnswer(content string) ([]claim, error) {
	if len(content) > answerBytesAtMost {
		content = content[:answerBytesAtMost]
	}
	for _, start := range openings(content, '{') {
		var body answerBody
		if json.NewDecoder(strings.NewReader(content[start:])).Decode(&body) != nil {
			continue
		}
		if pages := body.pages(); pages.given {
			return pages.claims, nil
		}
	}
	for _, start := range openings(content, '[') {
		if claims, complete := readList(content[start:]); complete || len(claims) > 0 {
			return claims, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errUnreadable, clipText(content, 200))
}

func readList(content string) ([]claim, bool) {
	list := json.NewDecoder(strings.NewReader(content))
	if _, err := list.Token(); err != nil {
		return nil, false
	}
	var claims []claim
	for list.More() {
		var next claim
		if list.Decode(&next) != nil || next.URL == "" {
			return claims, false
		}
		claims = append(claims, next)
	}
	_, err := list.Token()
	return claims, err == nil
}

func openings(content string, bracket byte) []int {
	var out []int
	for i := 0; i < len(content) && len(out) < openingsAtMost; i++ {
		if content[i] == bracket {
			out = append(out, i)
		}
	}
	return out
}

func clipText(text string, runes int) string {
	r := []rune(strings.TrimSpace(text))
	if len(r) <= runes {
		return string(r)
	}
	return string(r[:runes]) + "…"
}
