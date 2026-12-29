package gate

import (
	"regexp"
	"strings"
	"unicode"
)

const alienNoted = "В черновике иностранное слово «%s», которого нет ни в данных, ни в переписке."

var (
	quotedCode = regexp.MustCompile("(?s)```.*?```|`[^`]*`|https?://\\S+|[\\w-]+(?:\\.[\\w-]+)+")
	latinWord  = regexp.MustCompile(`(?:^|[^\p{L}\d_])([a-z]{4,})(?:$|[^\p{L}\d_])`)
)

func alienWord(draft, evidence string) string {
	text := quotedCode.ReplaceAllString(draft, " ")
	for _, r := range text {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Arabic, unicode.Hebrew, unicode.Thai) {
			return string(r)
		}
	}
	if !mostlyCyrillic(text) {
		return ""
	}
	known := strings.ToLower(evidence)
	for _, m := range latinWord.FindAllStringSubmatch(text, -1) {
		if !strings.Contains(known, m[1]) {
			return m[1]
		}
	}
	return ""
}

func mostlyCyrillic(text string) bool {
	cyrillic, latin := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	return cyrillic > 2*latin
}
