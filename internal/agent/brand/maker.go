package brand

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

const (
	makerPagesAtMost  = 3
	makerPagesTTL     = 24 * time.Hour
	excerptRunes      = 24000
	excerptHeadRunes  = 3000
	excerptReachRunes = 700
	figuresInRow      = 5
	ownWordsRunes     = 200

	systemPromptForMaker = `Ты находишь на собственном сайте производителя или сети страницы, где напечатана пищевая ценность его продуктов. Пользуйся инструментом поиска; первый запрос не дал такой страницы — поищи ещё раз другими словами.
Правила:
1. Подходит только сайт самого производителя или самой сети для страны пользователя: страну подсказывает его часовой пояс. Магазины, доставка, каталоги и справочники калорий не подходят.
2. Нужны страницы с числами: таблица пищевой ценности всего меню или ассортимента, в том числе файлом PDF (её называют «пищевая ценность», «калорийность», «состав», «аллергены»), или страница самого продукта.
3. Бренд в запросе — догадка бота и может быть ошибочной: верь словам пользователя.
4. Адреса бери только из результатов поиска. Подходящих страниц нет — верни пустой список pages: это правильный ответ.
5. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForMaker = `{"pages":[{"url":"","title":""}]}`

	systemPromptForExcerpt = `Тебе дан текст страницы с сайта производителя или сети. Ты находишь в нём продукт, о котором говорит пользователь, и переписываешь его числа.
Правила:
1. Числа копируй так, как они напечатаны. Никогда не считай, не пересчитывай, не округляй и не вспоминай по памяти.
2. Продукт определяют слова пользователя: название, вкус, размер, число штук. В меню сети он может называться иначе: на другом языке, синонимом, торговым именем. Узнавай его по смыслу, а не по совпадению букв. Размер не назван — бери обычный, а не увеличенный. Названного размера или числа штук на странице нет — бери ближайший к его словам.
3. Продукта на странице нет или его нельзя узнать уверенно — верни пустой список pages: это правильный ответ.
4. Подписи столбцов таблицы стоят в её начале: по ним разбери, где вес порции, белки, жиры, углеводы и калории.
5. Отвечай только JSON, без пояснений и текста вокруг.`
	answerFormatForExcerpt = `{"pages":[{"url":"","title":"","same_product":true,"variant":false,"kcal":null,"protein":null,"fat":null,"carbs":null,"fiber":null,"strength":null,"per_g":null,"pack_g":null,"piece_g":null,"pieces":null,"quote":""}]}`
	fieldsForExcerpt       = `Поля: url — адрес этой страницы; title — название продукта на ней; same_product — true, если это именно он; variant — true, если на странице только другой вкус той же линейки; kcal, protein, fat, carbs, fiber — энергия в ккал и граммы, числа как напечатаны; strength — крепость в процентах объёма, только у спиртного; per_g — на сколько граммов или миллилитров они даны, а если на порцию — вес порции; pack_g — вес порции или упаковки; piece_g — вес одной штуки, pieces — сколько штук в порции или упаковке; quote — дословная строка страницы с этими числами. Чего нет на странице, то null.`
)

type makerPage struct {
	url  string
	text string
}

type makerSite struct {
	once  sync.Once
	found time.Time
	pages []makerPage
}

func (f *Finder) makerSiteOf(q Query) *makerSite {
	key := sounded(q.Brand) + "|" + q.Place
	f.mu.Lock()
	defer f.mu.Unlock()
	if site, known := f.makers[key]; known && (site.found.IsZero() || f.now().Sub(site.found) < makerPagesTTL) {
		return site
	}
	if f.makers == nil {
		f.makers = map[string]*makerSite{}
	}
	site := &makerSite{}
	f.makers[key] = site
	return site
}

func (f *Finder) forgetMaker(site *makerSite) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key, known := range f.makers {
		if known == site {
			delete(f.makers, key)
		}
	}
}

func (f *Finder) makerPagesFor(ctx context.Context, q Query) []makerPage {
	site := f.makerSiteOf(q)
	site.once.Do(func() {
		addresses, err := f.askMaker(ctx, q)
		if err != nil {
			f.logger().Warn("сайт производителя не найден", zap.String("brand", q.Brand), zap.Error(err))
			f.forgetMaker(site)
			return
		}
		pages := f.load(ctx, addresses)
		f.mu.Lock()
		site.pages, site.found = pages, f.now()
		f.mu.Unlock()
		f.logger().Info("сайт производителя", zap.String("brand", q.Brand), zap.Strings("claimed", addresses), zap.Int("opened", len(pages)))
		if len(pages) < len(addresses) {
			f.forgetMaker(site)
		}
	})
	return site.pages
}

func (f *Finder) askMaker(ctx context.Context, q Query) ([]string, error) {
	claims, err := f.chat(ctx, openrouter.ChatRequest{
		Model: f.Model,
		Messages: []openrouter.Message{
			{Role: "system", Content: systemPromptForMaker},
			{Role: "user", Content: "Найди страницы с пищевой ценностью на сайте производителя или сети. Верни до 3 страниц, сначала общую таблицу.\n\n" + q.described() +
				"\nФормат ответа:\n" + answerFormatForMaker},
		},
		Tools:     []openrouter.Tool{openrouter.ServerTool(searchToolType, map[string]any{"mode": searchToolMode})},
		MaxTokens: searchTokens,
	})
	if err != nil {
		return nil, err
	}
	var addresses []string
	for _, c := range claims {
		address, ok := pageAddress(string(c.URL))
		if ok && !slices.Contains(addresses, address.String()) && len(addresses) < makerPagesAtMost {
			addresses = append(addresses, address.String())
		}
	}
	return addresses, nil
}

func (f *Finder) load(ctx context.Context, addresses []string) []makerPage {
	read := make([]makerPage, len(addresses))
	var wg sync.WaitGroup
	for i, address := range addresses {
		wg.Go(func() {
			got, err := f.fetchPage(ctx, address)
			if err != nil {
				f.logger().Debug("страница производителя не открылась", zap.String("url", address), zap.Error(err))
				return
			}
			read[i] = makerPage{url: address, text: got.text}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(read, func(p makerPage) bool { return p.text == "" })
}

func (f *Finder) makerClaims(ctx context.Context, q Query) []claim {
	if q.Place == "" || f.LLM == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, f.searchTimeout())
	defer cancel()
	var out []claim
	for _, p := range f.makerPagesFor(ctx, q) {
		read := f.readMaker(ctx, q, p)
		out = append(out, read...)
		if slices.ContainsFunc(read, claim.itself) {
			break
		}
	}
	return out
}

func (c claim) itself() bool { return bool(c.SameProduct) && !bool(c.Variant) }

func (f *Finder) readMaker(ctx context.Context, q Query, p makerPage) []claim {
	claims, err := f.chat(ctx, openrouter.ChatRequest{
		Model: f.Model,
		Messages: []openrouter.Message{
			{Role: "system", Content: systemPromptForExcerpt},
			{Role: "user", Content: q.described() + "Сообщение пользователя целиком: " + strings.TrimSpace(q.Message) +
				"\nАдрес страницы: " + p.url + "\n\nФормат ответа:\n" + answerFormatForExcerpt + "\n\n" + fieldsForExcerpt +
				"\n\nТекст страницы:\n" + excerpt(p.text, q)},
		},
		MaxTokens: searchTokens,
	})
	if err != nil {
		f.logger().Warn("страница производителя не прочитана", zap.String("url", p.url), zap.Error(err))
		return nil
	}
	for i := range claims {
		claims[i].URL, claims[i].Maker, claims[i].Local = looseText(p.url), true, true
	}
	return claims
}

func (q Query) described() string {
	product := strings.TrimSpace(q.Product)
	if product == "" {
		product = productNotNamed
	}
	return fmt.Sprintf("Как написал пользователь: %s; продукт: %s; бренд (догадка бота): %s\n", strings.TrimSpace(q.Said), product, strings.TrimSpace(q.Brand)) + q.ownWords() + q.whereabouts()
}

func (q Query) ownWords() string {
	said := fold(strings.ToLower(strings.TrimSpace(q.Said)))
	if said == "" {
		return ""
	}
	for line := range strings.Lines(q.Message) {
		for part := range strings.SplitSeq(line, ", ") {
			if part = strings.TrimSpace(part); strings.Contains(fold(strings.ToLower(part)), said) {
				return "Его слова об этой еде: " + clipText(part, ownWordsRunes) + "\n"
			}
		}
	}
	return ""
}

func excerpt(text string, q Query) string {
	text = unrepeated(text)
	runes := []rune(text)
	if len(runes) <= excerptRunes {
		return text
	}
	chosen := &selection{wanted: make([]bool, len(runes)), left: excerptRunes}
	chosen.take(0, excerptHeadRunes)
	lower := fold(strings.ToLower(text))
	if utf8.RuneCountInString(lower) == len(runes) {
		for _, stem := range slices.Concat(q.ownStems(), productStems(q.Said)) {
			chosen.around(lower, stem)
		}
	}
	chosen.rows(text)
	chosen.take(0, len(runes))
	return chosen.of(runes)
}

func unrepeated(text string) string {
	seen := map[string]bool{}
	var kept []string
	for line := range strings.Lines(text) {
		if bare := strings.TrimSpace(line); bare == "" || seen[bare] {
			continue
		} else {
			seen[bare] = true
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "")
}

type selection struct {
	wanted []bool
	left   int
}

func (s *selection) take(from, to int) {
	for i := max(from, 0); i < min(to, len(s.wanted)) && s.left > 0; i++ {
		if !s.wanted[i] {
			s.wanted[i] = true
			s.left--
		}
	}
}

func (s *selection) around(text, stem string) {
	for middle := 0; s.left > 0; {
		before, after, met := strings.Cut(text, stem)
		if !met {
			return
		}
		middle += utf8.RuneCountInString(before)
		s.take(middle-excerptReachRunes, middle+excerptReachRunes)
		text, middle = after, middle+utf8.RuneCountInString(stem)
	}
}

func (s *selection) rows(text string) {
	at, previous := 0, 0
	for line := range strings.Lines(text) {
		end := at + utf8.RuneCountInString(line)
		if len(numbersIn(line)) >= figuresInRow {
			s.take(previous, end)
		}
		previous, at = at, end
	}
}

func (s *selection) of(runes []rune) string {
	var b strings.Builder
	for i, r := range runes {
		switch {
		case s.wanted[i]:
			b.WriteRune(r)
		case i > 0 && s.wanted[i-1]:
			b.WriteString(" … ")
		}
	}
	return b.String()
}
