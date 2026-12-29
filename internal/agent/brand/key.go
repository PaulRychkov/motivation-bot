package brand

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var wordEndings = []string{
	"ами", "ями", "ого", "его", "ому", "ему", "ыми", "ими",
	"ах", "ях", "ов", "ев", "ей", "ом", "ем", "ой", "ий", "ый", "ая", "яя", "ое", "ее", "ые", "ие", "ую", "юю", "ам", "ям",
	"а", "я", "у", "ю", "е", "ы", "и", "о", "ь", "й",
}

const (
	stemRunesLeft   = 3
	fillerRunesMost = 2
)

var measuredSize = regexp.MustCompile(`(?i)\d+(?:[.,]\d+)?\s*(?:кг|гр|г|мл|л|kg|ml|g|l)(?:$|[^\p{L}\p{N}])`)

func (q Query) Key() string {
	var said strings.Builder
	for _, word := range wordsOf(q.Said) {
		said.WriteString(squash(stemOf(fold(word))))
	}
	key := said.String() + "|" + strings.Join(q.keyStems(), " ")
	if q.Place != "" {
		key += "|" + q.Place
	}
	return key
}

func (q Query) ownStems() []string {
	marks := append(productStems(q.Brand), productStems(q.Said)...)
	return slices.DeleteFunc(productStems(q.Product), func(stem string) bool { return slices.Contains(marks, stem) })
}

func (q Query) keyStems() []string {
	skip := slices.Concat(productStems(q.Brand), productStems(q.Said), productStems(strings.Join(q.Sizes, " ")))
	return slices.DeleteFunc(productStems(measuredSize.ReplaceAllString(q.Product, " ")), func(stem string) bool {
		return slices.Contains(skip, stem) || filler(stem)
	})
}

func filler(stem string) bool {
	return len([]rune(stem)) <= fillerRunesMost && !strings.ContainsFunc(stem, unicode.IsDigit)
}

func (q Query) serving() string {
	return strings.Join(productStems(strings.Join(q.Resizing, " ")), " ")
}

func servedAs(food models.BrandFood, q Query) models.BrandFood {
	if food.Serving == q.serving() {
		return food
	}
	if food.Pieces < 2 {
		food.PieceGrams = 0
	}
	food.PackGrams, food.Pieces, food.Sought = 0, 0, true
	return food
}

func squash(text string) string {
	var b strings.Builder
	for _, r := range fold(strings.ToLower(text)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func productStems(product string) []string {
	var stems []string
	for _, word := range wordsOf(product) {
		stems = append(stems, stemOf(fold(word)))
	}
	slices.Sort(stems)
	return slices.Compact(stems)
}

func stemOf(word string) string {
	runes := len([]rune(word))
	for _, ending := range wordEndings {
		if strings.HasSuffix(word, ending) && runes-len([]rune(ending)) >= stemRunesLeft {
			return strings.TrimSuffix(word, ending)
		}
	}
	return word
}
