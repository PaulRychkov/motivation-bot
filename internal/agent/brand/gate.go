package brand

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

var (
	ErrNotBrand = errors.New("это не продукт названного бренда")
	ErrNotSaid  = fmt.Errorf("%w: марки нет в словах пользователя", ErrNotBrand)
)

type Query struct {
	Brand     string
	Said      string
	Product   string
	Message   string
	Place     string
	Counted   bool
	Unweighed bool
	Sizes     []string
	Resizing  []string
	Fresh     bool
}

const (
	saidWordsAtMost    = 5
	stemRunesAtLeast   = 3
	endingRunesAtMost  = 2
	typoRunesAtLeast   = 6
	typosAtMost        = 2
	genericNotProvided = "не задан словарь обычной еды"
)

func (f *Finder) Allowed(q Query) error {
	if f.Generic == nil {
		return refusal(genericNotProvided)
	}
	if strings.TrimSpace(q.Brand) == "" {
		return refusal("бренд не назван")
	}
	said := wordsOf(q.Said)
	switch {
	case len(said) == 0:
		return refusal("пользователь не назвал бренд")
	case len(said) > saidWordsAtMost:
		return refusal("название бренда слишком длинное")
	}
	message := wordsOf(q.Message)
	var written []string
	for _, word := range said {
		found := mentioned(message, word)
		if found == "" {
			return fmt.Errorf("%w: «%s»", ErrNotSaid, word)
		}
		written = append(written, found)
	}
	named := withLetters(said)
	switch {
	case len(named) == 0:
		return refusal("название состоит только из чисел")
	case f.onlyGeneric(named), f.onlyGeneric(withLetters(written)):
		return refusal("название состоит из обычных слов о еде")
	}
	return nil
}

func refusal(reason string) error {
	return fmt.Errorf("%w: %s", ErrNotBrand, reason)
}

func (f *Finder) onlyGeneric(words []string) bool {
	for _, word := range words {
		if !f.generic(word) {
			return false
		}
	}
	return true
}

func (f *Finder) generic(word string) bool {
	return f.Generic(word) || f.Generic(fold(word))
}

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
}

func fold(word string) string {
	return strings.ReplaceAll(word, "ё", "е")
}

func withLetters(words []string) []string {
	var out []string
	for _, word := range words {
		if strings.IndexFunc(word, unicode.IsLetter) >= 0 {
			out = append(out, word)
		}
	}
	return out
}

func mentioned(message []string, word string) string {
	for _, same := range []func(a, b string) bool{sameWord, misspelled} {
		for _, other := range message {
			if same(word, other) {
				return other
			}
		}
	}
	return ""
}

func misspelled(a, b string) bool {
	left, right := []rune(fold(a)), []rune(fold(b))
	return min(len(left), len(right)) >= typoRunesAtLeast && left[0] == right[0] && edits(left, right) <= typosAtMost
}

func sameWord(a, b string) bool {
	a, b = fold(a), fold(b)
	if a == b {
		return true
	}
	if strings.IndexFunc(a, unicode.IsDigit) >= 0 || strings.IndexFunc(b, unicode.IsDigit) >= 0 {
		return false
	}
	left, right := []rune(a), []rune(b)
	common := commonPrefix(left, right)
	return common >= stemRunesAtLeast && len(left)-common <= endingRunesAtMost && len(right)-common <= endingRunesAtMost
}

func edits(a, b []rune) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range a {
		diagonal := row[0]
		row[0] = i + 1
		for j := range b {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

func commonPrefix(a, b []rune) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}
