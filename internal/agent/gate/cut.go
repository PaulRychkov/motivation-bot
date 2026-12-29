package gate

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const wholeShare = 0.8

var (
	sentenceRe = regexp.MustCompile(`[^.!?…\n]*(?:[.!?…]+[^\s.!?…\p{Lu}][^.!?…\n]*)*[.!?…]*[ \t]*\n*`)
	emptyLines = regexp.MustCompile(`\n{3,}`)
)

func without(draft string, pieces []string) (text string, whole, cut bool) {
	var kept []string
	found, whole := map[string]bool{}, true
	for _, sentence := range sentenceRe.FindAllString(draft, -1) {
		own, dropped, covered := plain(sentence), false, 0
		for _, piece := range pieces {
			p := plain(piece)
			switch {
			case own == "" || p == "":
				continue
			case strings.Contains(own, p):
				dropped, covered = true, covered+utf8.RuneCountInString(p)
			case strings.Contains(p, own):
				dropped, covered = true, utf8.RuneCountInString(own)
			default:
				continue
			}
			found[p] = true
		}
		if !dropped {
			kept = append(kept, sentence)
			continue
		}
		whole = whole && float64(covered) >= wholeShare*float64(utf8.RuneCountInString(own))
	}
	for _, piece := range pieces {
		if p := plain(piece); p != "" && !found[p] {
			return "", false, false
		}
	}
	text = strings.TrimSpace(emptyLines.ReplaceAllString(strings.Join(kept, ""), "\n\n"))
	return text, whole, text != ""
}

func plain(text string) string {
	return strings.Trim(strings.ToLower(strings.Join(strings.Fields(text), " ")), " .,;:!?…-—«»\"()")
}
