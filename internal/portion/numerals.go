package portion

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	spelledLeast    = 11
	spelledTensFrom = 20
	spelledHundred  = 100
	spelledTen      = 10
)

var spokenWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

func (t *Tables) spelledNumbers(text string) (string, []float64) {
	spans := spokenWord.FindAllStringIndex(text, -1)
	var out strings.Builder
	var values []float64
	copied := 0
	for i := 0; i < len(spans); {
		value, next := t.numeralRun(text, spans, i)
		if next == i {
			i++
			continue
		}
		if value >= spelledLeast {
			out.WriteString(text[copied:spans[i][0]])
			out.WriteString(strconv.Itoa(int(value)))
			copied = spans[next-1][1]
			values = append(values, value)
		}
		i = next
	}
	out.WriteString(text[copied:])
	return out.String(), values
}

func (t *Tables) numeralRun(text string, spans [][]int, from int) (float64, int) {
	total, ok := t.numeralAt(text, spans[from])
	if !ok {
		return 0, from
	}
	next := from + 1
	for next < len(spans) && strings.TrimSpace(text[spans[next-1][1]:spans[next][0]]) == "" {
		part, isNumeral := t.numeralAt(text, spans[next])
		if !isNumeral || !numeralsJoin(total, part) {
			break
		}
		total += part
		next++
	}
	return total, next
}

func (t *Tables) numeralAt(text string, span []int) (float64, bool) {
	value, ok := t.words.Numerals[strings.ReplaceAll(text[span[0]:span[1]], "ё", "е")]
	return value, ok
}

func numeralsJoin(total, part float64) bool {
	base, added := int(total), int(part)
	switch {
	case added < spelledTen:
		return base%spelledTen == 0 && base >= spelledTensFrom
	case added < spelledHundred:
		return base%spelledHundred == 0 && base >= spelledHundred
	}
	return false
}
