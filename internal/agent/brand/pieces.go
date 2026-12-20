package brand

import (
	"context"
	"math"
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
	answerFormatForPieces = `{"pages":[{"url":"","title":"","piece_g":null,"pieces":null,"quote":""}]}`
	pageFieldsForPieces   = `Поля страницы: url — адрес страницы из результатов поиска; title — заголовок; piece_g — вес одной штуки в граммах; pieces — сколько штук в упаковке; quote — дословный фрагмент страницы с этим числом. Чего нет на странице, то null.`
	pieceAgreement        = 0.15
	pieceWordReach        = 40
)

var pieceWords = []string{"шт", "штук", "pcs", "piece"}

func (q Query) needsPiece(food models.BrandFood) bool {
	return q.Counted && food.PackGrams > 0 && food.PieceGrams <= 0 && food.Pieces <= 1
}

func (f *Finder) addPieces(ctx context.Context, queries []Query, out []Found) {
	byKey := map[string][]int{}
	for i := range out {
		if out[i].OK && queries[i].needsPiece(out[i].Food) {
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
	prompt := "Продукт: " + product + "\nКак написал пользователь: " + q.Said + "\nВес упаковки: " + strconv.FormatFloat(food.PackGrams, 'f', -1, 64) +
		" г.\nНайди вес одной штуки или число штук в упаковке. Верни до 4 страниц.\n\nФормат ответа:\n" + answerFormatForPieces + "\n\n" + pageFieldsForPieces
	return openrouter.ChatRequest{
		Model: model,
		Messages: []openrouter.Message{
			{Role: "system", Content: systemPromptForPieces},
			{Role: "user", Content: prompt},
		},
		Tools:     []openrouter.Tool{openrouter.ServerTool(searchToolType, map[string]any{"mode": searchToolMode})},
		MaxTokens: tokensForFraming + tokensPerProduct,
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
	answers, err := parseAnswer(reply.Content, 1)
	if err != nil || len(answers) == 0 {
		f.logger().Warn("ответ о весе штуки не прочитан", zap.String("key", food.Key), zap.Error(err))
		return food, false
	}
	claims := answers[0].Claims
	weights := make([]float64, len(claims))
	var wg sync.WaitGroup
	for i := range claims[:min(len(claims), pagesAtMost)] {
		wg.Go(func() { weights[i] = f.printedPiece(ctx, q, food.PackGrams, claims[i]) })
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
	food.PieceGrams = rounded(median(agreeing))
	for _, s := range sources {
		if !slices.Contains(food.Sources, s) {
			food.Sources = append(food.Sources, s)
		}
	}
	f.logger().Info("вес штуки найден", zap.String("key", food.Key), zap.Float64("grams", food.PieceGrams), zap.Int("pages", len(agreeing)))
	return food, true
}

func (f *Finder) printedPiece(ctx context.Context, q Query, pack float64, c claim) float64 {
	address, ok := pageAddress(string(c.URL))
	if !ok {
		return 0
	}
	text, err := f.fetchText(ctx, address.String())
	if err != nil || !mentionsBrand(text, q) {
		return 0
	}
	switch {
	case c.PieceGrams.Set && c.PieceGrams.Value > 0 && c.PieceGrams.Value < pack && printedByPieces(text, c.PieceGrams.Value):
		return c.PieceGrams.Value
	case c.Pieces.Set && c.Pieces.Value >= 2 && c.Pieces.Value <= piecesAtMost && c.Pieces.Value == math.Round(c.Pieces.Value) && printedByPieces(text, c.Pieces.Value):
		return pack / c.Pieces.Value
	}
	return 0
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
