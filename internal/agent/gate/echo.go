package gate

import (
	"regexp"
	"strings"
)

const (
	stemLetters = 5
	wordLeast   = 4
	echoLeast   = 6
	echoShare   = 0.6
	echoNoted   = "\n## Замечено программой\nЧерновик почти дословно повторяет твой прежний ответ: «%s»\n"
)

var wordRe = regexp.MustCompile(`\p{L}+|\d+(?:[.,]\d+)?`)

func echoOf(draft string, replied []string) string {
	now := stems(draft)
	if len(now) < echoLeast {
		return ""
	}
	for i := len(replied) - 1; i >= 0; i-- {
		before, shared := stems(replied[i]), 0
		for w := range before {
			if now[w] {
				shared++
			}
		}
		if float64(shared) >= echoShare*float64(len(now)+len(before)-shared) {
			return replied[i]
		}
	}
	return ""
}

func stems(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), -1) {
		r := []rune(w)
		if r[0] >= '0' && r[0] <= '9' {
			out[w] = true
			continue
		}
		if len(r) >= wordLeast {
			out[string(r[:min(len(r), stemLetters)])] = true
		}
	}
	return out
}
