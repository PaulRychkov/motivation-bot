package transcript

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	sorryRe  = regexp.MustCompile(`(?i)(?:приношу (?:свои |искренние )?извинения|извиняюсь|извините|извини|прошу прощения|простите|прости)`)
	clauseRe = regexp.MustCompile(`^[^,.;!?—\n]*`)
	aboutRe  = regexp.MustCompile(`(?i)извин|прости|прощен`)
	quotedRe = regexp.MustCompile(`«[^»]*»|"[^"]*"`)
)

func WithoutApology(text, asked string) string {
	if aboutRe.MatchString(asked) || sorryQuoted(text) {
		return text
	}
	for from := 0; from < len(text); {
		at := sorryRe.FindStringIndex(text[from:])
		if at == nil {
			break
		}
		start, end := from+at[0], from+at[1]
		if letterBefore(text, start) || letterAfter(text, end) {
			from = end
			continue
		}
		head := strings.TrimRight(text[:start], " ")
		tail := text[end+len(clauseRe.FindString(text[end:])):]
		opens := head == "" || strings.ContainsRune("\n.!?…", lastRune(head))
		if !opens {
			head = strings.TrimRight(strings.TrimSuffix(strings.TrimSuffix(head, " и"), " но"), " ,;—-")
		}
		text, from = joined(head, tail, opens), len(head)
	}
	return strings.TrimSpace(text)
}

func joined(head, tail string, opens bool) string {
	if !opens {
		return head + tail
	}
	tail = strings.TrimLeft(tail, " ,.;!?—-")
	if first, size := utf8.DecodeRuneInString(tail); size > 0 {
		tail = string(unicode.ToUpper(first)) + tail[size:]
	}
	if head != "" && !strings.HasSuffix(head, "\n") && !strings.HasPrefix(tail, "\n") {
		head += " "
	}
	return head + tail
}

func sorryQuoted(text string) bool {
	for _, quoted := range quotedRe.FindAllString(text, -1) {
		if sorryRe.MatchString(quoted) {
			return true
		}
	}
	return false
}

func letterBefore(text string, at int) bool {
	r, size := utf8.DecodeLastRuneInString(text[:at])
	return size > 0 && unicode.IsLetter(r)
}

func letterAfter(text string, at int) bool {
	r, size := utf8.DecodeRuneInString(text[at:])
	return size > 0 && unicode.IsLetter(r)
}

func lastRune(text string) rune {
	r, _ := utf8.DecodeLastRuneInString(text)
	return r
}
