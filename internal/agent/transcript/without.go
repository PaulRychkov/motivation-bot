package transcript

import (
	"regexp"
	"strings"
)

const (
	quotedLeast = 2
	quoteMarks  = " \t\n.,!?…:;—–-*_«»\"()"
	clauseMarks = ",;:—–-("
	looseMarks  = " \t*_"
)

var (
	sentenceEndRe   = regexp.MustCompile(`[.!?…]+["»)*_]*(?:\s|$)|\n|$`)
	sentenceStartRe = regexp.MustCompile(`[.!?…]+["»)*_]*\s+|\n`)
)

func Without(text, phrase string) (string, bool) {
	words := strings.Fields(strings.Trim(phrase, quoteMarks))
	if len(words) < quotedLeast {
		return text, false
	}
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	at := regexp.MustCompile(`(?i)` + strings.Join(words, `[\s*_]+`)).FindStringIndex(text)
	if at == nil {
		return text, false
	}
	head, tail := closed(text[:at[0]]), text[at[1]:]
	end := sentenceEndRe.FindStringIndex(tail)
	newline := strings.HasSuffix(tail[:end[1]], "\n")
	tail = tail[end[1]:]
	switch {
	case newline && head != "" && !strings.HasSuffix(head, "\n"):
		head = strings.TrimRight(head, " \t") + "\n"
	case !newline && strings.HasSuffix(head, "."):
		head += " "
	}
	return strings.TrimSpace(gapRe.ReplaceAllString(head+tail, "\n\n")), true
}

func closed(head string) string {
	clause := strings.TrimRight(head, looseMarks)
	if clause != "" && strings.Contains(clauseMarks, lastRune(clause)) {
		if kept := strings.TrimRight(clause, clauseMarks+looseMarks); kept != "" && !strings.HasSuffix(kept, "\n") {
			return kept + "."
		}
	}
	starts := sentenceStartRe.FindAllStringIndex(head, -1)
	if len(starts) == 0 {
		return ""
	}
	return head[:starts[len(starts)-1][1]]
}

func lastRune(text string) string {
	r := []rune(text)
	return string(r[len(r)-1])
}
