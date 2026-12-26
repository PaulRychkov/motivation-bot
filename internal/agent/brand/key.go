package brand

import (
	"slices"
	"strings"
	"unicode"
)

var wordEndings = []string{
	"ами", "ями", "ого", "его", "ому", "ему", "ыми", "ими",
	"ах", "ях", "ов", "ев", "ей", "ом", "ем", "ой", "ий", "ый", "ая", "яя", "ое", "ее", "ые", "ие", "ую", "юю", "ам", "ям",
	"а", "я", "у", "ю", "е", "ы", "и", "о", "ь", "й",
}

const stemRunesLeft = 3

func (q Query) Key() string {
	key := squash(q.Said) + "|" + strings.Join(q.ownStems(), " ")
	if q.Place != "" {
		key += "|" + q.Place
	}
	return key
}

func (q Query) ownStems() []string {
	marks := append(productStems(q.Brand), productStems(q.Said)...)
	return slices.DeleteFunc(productStems(q.Product), func(stem string) bool { return slices.Contains(marks, stem) })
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
