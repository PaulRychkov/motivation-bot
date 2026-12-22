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
	tokensPerProduct      = 1500
	tokensForFraming      = 2000
	openingsAtMost        = 24
	answerBytesAtMost     = 400 << 10
	productNotNamed       = "не уточнён"
	systemPromptForSearch = `Ты находишь в интернете пищевую ценность конкретных продуктов конкретных брендов. Пользуйся инструментом поиска; по каждому продукту ищи отдельно (вызывай поиск столько раз, сколько нужно).
Правила:
1. Числа бери только со страниц из результатов поиска и копируй так, как они напечатаны. Никогда не считай, не пересчитывай, не округляй, не вспоминай числа по памяти и не угадывай.
2. Страница подходит, только если на ней напечатана пищевая ценность именно этого продукта этого бренда: сайт производителя, магазина или каталога. Страницы про другие продукты не включай.
3. Один товар в разных странах бывает разного состава. Сначала бери страницы на языке, на котором написал пользователь; на других языках — только если таких нет.
4. Если подходящих страниц нет, верни для продукта пустой список pages: это правильный ответ.
5. Продукт определяют слова пользователя. Бренд в запросе — догадка бота и может быть ошибочной: если по словам пользователя находится продукт другого производителя, бери его, а не продукт с похожим названием от бренда-догадки.
6. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForSearch = `{"products":[{"n":1,"pages":[{"url":"","title":"","same_product":true,"variant":false,"kcal":null,"protein":null,"fat":null,"carbs":null,"fiber":null,"per_g":null,"pack_g":null,"piece_g":null,"pieces":null,"quote":""}]}]}`
	pageFieldsForSearch   = `Поля страницы:
- url: адрес страницы из результатов поиска;
- title: заголовок страницы;
- same_product: true, только если на странице именно этот продукт этого бренда (тот же вкус и та же линейка);
- variant: true, если на странице другой вкус или фасовка той же линейки того же бренда, а нужного продукта нет; тогда same_product равен false;
- kcal, protein, fat, carbs, fiber: энергия в ккал, белки, жиры, углеводы и клетчатка в граммах, числа как напечатаны на странице, без пересчёта;
- per_g: на сколько граммов (или миллилитров) продукта напечатаны эти числа: 100, 50, 30; если числа даны на порцию, вес порции;
- pack_g: вес упаковки в граммах, piece_g: вес одной штуки, pieces: сколько штук в упаковке; только если напечатаны на странице, иначе null;
- quote: дословный фрагмент страницы с этими числами, с указанием, на сколько граммов они даны, и с весами, если они напечатаны.
Для каждого продукта верни объект с его номером n. Если ничего подходящего нет, pages пустой список.`
)

var (
	ErrNoAnswer      = errors.New("модель не ответила по продукту")
	errUnreadable    = errors.New("ответ модели нельзя прочитать")
	errEmptyAnswer   = errors.New("модель вернула пустой ответ")
	errModelNotWired = errors.New("не задана модель для поиска")
)

type productPages struct {
	Answered bool
	Claims   []claim
}

func searchRequest(model string, batch []Query) openrouter.ChatRequest {
	return openrouter.ChatRequest{
		Model: model,
		Messages: []openrouter.Message{
			{Role: "system", Content: systemPromptForSearch},
			{Role: "user", Content: searchPrompt(batch)},
		},
		Tools:     []openrouter.Tool{openrouter.ServerTool(searchToolType, map[string]any{"mode": searchToolMode})},
		MaxTokens: tokensForFraming + tokensPerProduct*len(batch),
	}
}

func searchPrompt(batch []Query) string {
	var b strings.Builder
	b.WriteString("Найди пищевую ценность продуктов. Для каждого продукта верни до 4 страниц с разных сайтов из результатов поиска.\n\nПродукты:\n")
	for i, q := range batch {
		product := strings.TrimSpace(q.Product)
		if product == "" {
			product = productNotNamed
		}
		fmt.Fprintf(&b, "%d. как написал пользователь: %s; продукт: %s; бренд (догадка бота): %s\n", i+1, strings.TrimSpace(q.Said), product, strings.TrimSpace(q.Brand))
	}
	b.WriteString("\nФормат ответа:\n" + answerFormatForSearch + "\n\n" + pageFieldsForSearch)
	return b.String()
}

func (f *Finder) ask(ctx context.Context, batch []Query) ([]productPages, error) {
	if f.LLM == nil {
		return nil, errModelNotWired
	}
	ctx, cancel := context.WithTimeout(ctx, f.searchTimeout())
	defer cancel()
	reply, err := f.LLM.Chat(ctx, searchRequest(f.Model, batch))
	if err != nil {
		return nil, fmt.Errorf("поиск по интернету: %w", err)
	}
	if strings.TrimSpace(reply.Content) == "" {
		return nil, errEmptyAnswer
	}
	return parseAnswer(reply.Content, len(batch))
}

type answerBody struct {
	Products []struct {
		N     number          `json:"n"`
		Pages json.RawMessage `json:"pages"`
	} `json:"products"`
	Pages json.RawMessage `json:"pages"`
}

func parseAnswer(content string, count int) ([]productPages, error) {
	if len(content) > answerBytesAtMost {
		content = content[:answerBytesAtMost]
	}
	for _, start := range openings(content, '{') {
		var body answerBody
		if json.NewDecoder(strings.NewReader(content[start:])).Decode(&body) != nil {
			continue
		}
		if body.Products != nil {
			return productsFrom(body, count), nil
		}
		if len(body.Pages) > 0 && count == 1 {
			return []productPages{pagesFrom(body.Pages)}, nil
		}
	}
	if count == 1 {
		for _, start := range openings(content, '[') {
			var claims []claim
			if json.NewDecoder(strings.NewReader(content[start:])).Decode(&claims) == nil {
				return []productPages{{Answered: true, Claims: claims}}, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: %s", errUnreadable, clipText(content, 200))
}

func productsFrom(body answerBody, count int) []productPages {
	out := make([]productPages, count)
	for i, product := range body.Products {
		n := i + 1
		if product.N.Set {
			n = int(product.N.Value)
		}
		if n < 1 || n > count || out[n-1].Answered {
			continue
		}
		out[n-1] = pagesFrom(product.Pages)
	}
	return out
}

func pagesFrom(raw json.RawMessage) productPages {
	if len(raw) == 0 {
		return productPages{}
	}
	if string(raw) == "null" {
		return productPages{Answered: true}
	}
	var claims []claim
	if json.Unmarshal(raw, &claims) != nil {
		return productPages{}
	}
	return productPages{Answered: true, Claims: claims}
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
