package gate

import (
	"regexp"
	"strings"
)

const scoreNoted = "Оценки «%s» нет ни в данных, ни в словах Павла."

var (
	scoreGiven = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(?:из|/)\s*(100?|5)(?:$|[^\d.,]|[.,](?:$|\D))`)
	scoreTalk  = regexp.MustCompile(`(?i)оцен|балл|рейтинг`)
	sentences  = regexp.MustCompile(`[.!?…](?:\s|$)|\n`)
)

func unknownScore(draft, evidence string) string {
	known := map[string]bool{}
	for _, m := range scoreGiven.FindAllStringSubmatch(evidence, -1) {
		known[pair(m)] = true
	}
	for _, sentence := range sentences.Split(draft, -1) {
		if !scoreTalk.MatchString(sentence) {
			continue
		}
		for _, m := range scoreGiven.FindAllStringSubmatch(sentence, -1) {
			if !known[pair(m)] {
				return m[1] + " из " + m[2]
			}
		}
	}
	return ""
}

func pair(m []string) string { return strings.ReplaceAll(m[1], ",", ".") + "/" + m[2] }
