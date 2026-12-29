package gate

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	scoreGiven = regexp.MustCompile(`(\d+(?:[.,]\d+)?)\s*(?:из|/)\s*(100?|5)(?:$|[^\d.,]|[.,](?:$|\D))`)
	scoreTalk  = regexp.MustCompile(`(?i)оцен|балл|рейтинг`)
	scaleAsked = regexp.MustCompile(`(?i)из\s*100?(?:$|\D)|балл|шкал|от\s*(?:0|1|нуля|одного)\s*до`)
	sentences  = regexp.MustCompile(`[.!?…](?:\s|$)|\n`)
)

func inventedScore(draft, evidence, said string) string {
	if scaleAsked.MatchString(said) {
		return ""
	}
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
				return fmt.Sprintf("Оценка «%s из %s» не из данных: программа такой не ставила. Назови оценку, которая есть в данных, а если её нет — скажи это одной фразой и назови главное словами, без баллов.", m[1], m[2])
			}
		}
	}
	return ""
}

func pair(m []string) string { return strings.ReplaceAll(m[1], ",", ".") + "/" + m[2] }
