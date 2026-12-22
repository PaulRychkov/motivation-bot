package transcript

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const echoLeast = 15

var (
	sentenceRe = regexp.MustCompile(`[^.!?…]*[.!?…]+\s*|[^.!?…]+$`)
	gapRe      = regexp.MustCompile(`\n{3,}`)
)

type echo struct{ last string }

func (e *echo) repeats(piece string) bool {
	key := strings.Join(strings.Fields(strings.ToLower(piece)), " ")
	if key == "" {
		return false
	}
	same := key == e.last && utf8.RuneCountInString(key) >= echoLeast
	e.last = key
	return same
}

func Once(text string) string {
	var lines, sentences echo
	var out []string
	for _, line := range strings.Split(text, "\n") {
		kept := sentences.drop(line)
		if (kept == "" && line != "") || lines.repeats(kept) {
			continue
		}
		out = append(out, kept)
	}
	return strings.TrimSpace(gapRe.ReplaceAllString(strings.Join(out, "\n"), "\n\n"))
}

func (e *echo) drop(line string) string {
	var b strings.Builder
	for _, s := range sentenceRe.FindAllString(line, -1) {
		if !e.repeats(s) {
			b.WriteString(s)
		}
	}
	return b.String()
}
