package brand

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	systemPromptForPieces = `Ты находишь в интернете, сколько весит одна штука продукта или сколько штук в его упаковке. Пользуйся инструментом поиска.
Правила:
1. Числа бери только со страниц из результатов поиска и копируй так, как они напечатаны: вес одной штуки (порция «1 шт», «штука») или число штук в упаковке. Никогда не считай, не вспоминай по памяти и не угадывай.
2. Страница подходит, только если она про этот самый продукт этого производителя.
3. Если подходящих страниц нет, верни пустой список pages: это правильный ответ.
4. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForPieces = `{"pages":[{"url":"","title":"","piece_g":null,"pieces":null,"pack_g":null,"quote":""}]}`
	pageFieldsForPieces   = `Поля страницы: url — адрес страницы из результатов поиска; title — заголовок; piece_g — вес одной штуки в граммах; pieces — сколько штук в упаковке; pack_g — вес всей этой упаковки в граммах, со всеми штуками вместе: «30 г х 5 шт» — это piece_g 30 и pieces 5, а pack_g нет; quote — дословный фрагмент страницы с этими числами. Чего нет на странице, то null.`
	systemPromptForWeight = `Ты находишь в интернете, сколько весит продукт в магазинной упаковке. Пользуйся инструментом поиска: в запрос поставь название и слова «вес г купить».
Правила:
1. Вес бери только со страниц из результатов поиска и копируй так, как он напечатан. В магазинах он часто стоит прямо в названии товара. Никогда не считай, не вспоминай по памяти и не угадывай.
2. Страница подходит, только если она про этот самый продукт этого производителя. 100 г, на которые даны калории, — не вес продукта.
3. Если подходящих страниц нет, верни пустой список pages: это правильный ответ.
4. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForWeight = `{"pages":[{"url":"","title":"","piece_g":null,"pack_g":null,"pieces":null,"quote":""}]}`
	pageFieldsForWeight   = `Поля страницы: url — адрес страницы из результатов поиска; title — заголовок; piece_g — вес одной штуки в граммах; pack_g — вес всей упаковки в граммах; pieces — сколько штук в этой упаковке: «30 г х 5 шт» — это piece_g 30 и pieces 5, а pack_g нет; quote — дословный фрагмент страницы с этими числами. Чего нет на странице, то null.`
	pieceAgreement        = 0.15
	pieceWordReach        = 40
)

var (
	pieceWords      = []string{"шт", "штук", "pcs", "piece"}
	multiplePattern = regexp.MustCompile(`(?i)[(x×х]\s*(\d{1,3})(?:\s*\)|[^\d.,\p{L}]|$)`)
	gramsPattern    = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)[\s\p{Z}]*(?:г|гр|грамм\p{L}*|g|gr|grams?)(?:[^\p{L}]|$)`)
)

func (q Query) needsPiece(food models.BrandFood) bool {
	return q.Counted && food.PackGrams > 0 && food.PieceGrams <= 0 && food.Pieces <= 1
}

func (q Query) needsWeight(food models.BrandFood) bool {
	return q.Unweighed && food.PackGrams <= 0 && food.PieceGrams <= 0
}

func (f *Finder) addPieces(ctx context.Context, queries []Query, out []Found) {
	byKey := map[string][]int{}
	for i := range out {
		if out[i].OK && (queries[i].needsPiece(out[i].Food) || queries[i].needsWeight(out[i].Food)) {
			byKey[out[i].Food.Key] = append(byKey[out[i].Food.Key], i)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, same := range byKey {
		wg.Go(func() {
			food, ok := f.piecesOf(ctx, queries[same[0]], out[same[0]].Food)
			if !ok {
				return
			}
			f.remember(ctx, food)
			mu.Lock()
			defer mu.Unlock()
			for _, i := range same {
				out[i].Food = food
			}
		})
	}
	wg.Wait()
}

func piecesRequest(model string, q Query, food models.BrandFood) openrouter.ChatRequest {
	product := food.Title
	if product == "" {
		product = productName(q)
	}
	system, prompt := systemPromptForPieces, "Продукт: "+product+"\nКак написал пользователь: "+q.Said+"\nВес упаковки: "+strconv.FormatFloat(food.PackGrams, 'f', -1, 64)+
		" г.\nНайди вес одной штуки или число штук в упаковке. Верни до 4 страниц.\n\nФормат ответа:\n"+answerFormatForPieces+"\n\n"+pageFieldsForPieces
	if q.needsWeight(food) {
		system, prompt = systemPromptForWeight, "Продукт: "+strings.TrimSpace(q.Brand+" "+q.Product)+"\nКак написал пользователь: "+q.Said+"\nСтраница с его составом: "+product+"\n"+q.whereabouts()+
			"Найди вес одной штуки или одной упаковки. Верни до 4 страниц с разных сайтов.\n\nФормат ответа:\n"+answerFormatForWeight+"\n\n"+pageFieldsForWeight
	}
	return openrouter.ChatRequest{
		Model: model,
		Messages: []openrouter.Message{
			{Role: "system", Content: system},
			{Role: "user", Content: prompt},
		},
		Tools:     []openrouter.Tool{openrouter.ServerTool(searchToolType, map[string]any{"mode": searchToolMode})},
		MaxTokens: searchTokens,
	}
}

func (f *Finder) piecesOf(ctx context.Context, q Query, food models.BrandFood) (models.BrandFood, bool) {
	if f.LLM == nil {
		return food, false
	}
	ctx, cancel := context.WithTimeout(ctx, f.searchTimeout()+f.pageTimeout())
	defer cancel()
	reply, err := f.LLM.Chat(ctx, piecesRequest(f.Model, q, food))
	if err != nil {
		f.logger().Warn("поиск веса штуки не удался", zap.String("key", food.Key), zap.Error(err))
		return food, false
	}
	claims, err := parseAnswer(reply.Content)
	if err != nil {
		f.logger().Warn("ответ о весе штуки не прочитан", zap.String("key", food.Key), zap.Error(err))
		return food, false
	}
	weights := make([]float64, len(claims))
	var wg sync.WaitGroup
	for i := range claims[:min(len(claims), pagesAtMost)] {
		wg.Go(func() { weights[i] = f.printedPiece(ctx, q, food, claims[i]) })
	}
	wg.Wait()
	var found []float64
	var sources []string
	for i, w := range weights {
		if w > 0 {
			found = append(found, w)
			address, _ := pageAddress(string(claims[i].URL))
			sources = append(sources, address.String())
		}
	}
	if len(found) == 0 {
		f.logger().Info("вес штуки не найден", zap.String("key", food.Key), zap.Int("pages", len(claims)))
		return food, false
	}
	middle := median(found)
	agreeing := slices.DeleteFunc(slices.Clone(found), func(w float64) bool { return math.Abs(w-middle) > pieceAgreement*middle })
	if len(agreeing)*2 < len(found) {
		f.logger().Info("веса штуки расходятся", zap.String("key", food.Key), zap.Float64s("grams", found))
		return food, false
	}
	if found := rounded(median(agreeing)); q.needsWeight(food) && !q.Counted {
		food.PackGrams = found
	} else {
		food.PieceGrams = found
	}
	for _, s := range sources {
		if !slices.Contains(food.Sources, s) {
			food.Sources = append(food.Sources, s)
		}
	}
	f.logger().Info("вес штуки найден", zap.String("key", food.Key), zap.Float64("grams", max(food.PieceGrams, food.PackGrams)), zap.Int("pages", len(agreeing)))
	return food, true
}

func (f *Finder) printedPiece(ctx context.Context, q Query, food models.BrandFood, c claim) float64 {
	address, ok := pageAddress(string(c.URL))
	if !ok {
		return 0
	}
	found, err := f.fetchPage(ctx, address.String())
	if err != nil || !found.about(q, address.String()) {
		return 0
	}
	text, pack := found.text, food.PackGrams
	if q.needsWeight(food) {
		return c.printedWeight(text, q.Counted)
	}
	return c.pieceWithin(text, pack)
}

func (c claim) several() bool {
	return c.Pieces.Value >= 2 && c.Pieces.Value <= piecesAtMost && c.Pieces.Value == math.Round(c.Pieces.Value)
}

func (c claim) pieceWithin(text string, pack float64) float64 {
	if one := c.PieceGrams.Value; one > 0 {
		if one <= pack && printedByPieces(text, one) {
			return one
		}
		return 0
	}
	one := c.PackGrams.Value / max(c.Pieces.Value, 1)
	if !c.several() || !printedByPieces(text, c.Pieces.Value) || !printedInGrams(text, c.PackGrams.Value) || one > pack {
		return 0
	}
	return one
}

func (c claim) printedWeight(text string, counted bool) float64 {
	switch {
	case counted && printedInGrams(text, c.PieceGrams.Value):
		return c.PieceGrams.Value
	case !printedInGrams(text, c.PackGrams.Value):
		return 0
	case counted && c.several() && printedByPieces(text, c.Pieces.Value):
		return c.PackGrams.Value / c.Pieces.Value
	case counted && c.several():
		return 0
	}
	return c.PackGrams.Value
}

func countsPieces(text string, count float64) bool {
	return printedByPieces(text, count) || slices.ContainsFunc(multiplePattern.FindAllStringSubmatch(text, -1), func(found []string) bool {
		printed, err := strconv.ParseFloat(found[1], 64)
		return err == nil && printed == count
	})
}

func printedInGrams(text string, value float64) bool {
	if value <= 0 || value > packGramsAtMost {
		return false
	}
	return slices.ContainsFunc(gramsPattern.FindAllStringSubmatch(text, -1), func(found []string) bool {
		printed, err := strconv.ParseFloat(strings.Replace(found[1], ",", ".", 1), 64)
		return err == nil && sameNumber(printed, value)
	})
}

func printedByPieces(text string, value float64) bool {
	for _, n := range numbersIn(text) {
		if !sameNumber(n.value, value) {
			continue
		}
		around := strings.ToLower(text[max(0, n.at-pieceWordReach):min(len(text), n.at+pieceWordReach)])
		for _, word := range pieceWords {
			if strings.Contains(around, word) {
				return true
			}
		}
	}
	return false
}
