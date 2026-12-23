package portion

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	halfPrefix    = "пол"
	halfAsShare   = "половина"
	halfAsFigure  = "0,5"
	halfDescribed = 3
	oneAndHalf    = 1.5
	halvedLeast   = 3
	partOfDay     = `(?:час|минут|секунд|сутк|дня|дней|ноч|недел|месяц|год)\p{L}*|(?:перв|втор|трет|четверт|пят|шест|седьм|восьм|девят|десят|одиннадцат|двенадцат)(?:ого|ьего)`
	hedgeWords    = `(?:чуть(?:[-\s]*чуть)?|чутка|немного|немножко|капельку)`
	hedgedWords   = `(?:по)?(?:больше|меньше)|более|менее`
	clauseEnds    = `[,;]\s|[;()—–\n]`
)

var (
	halvedMeasure = regexp.MustCompile(`^(?:(?:стакан|чашк|кружк|ложк|литр|кило|куск|кусоч|ломт|штук|дольк)\p{L}*|` + containerRaw + `)$`)
	halvedTime    = regexp.MustCompile(`^(?:` + partOfDay + `)$`)
	describing    = regexp.MustCompile(`^\p{L}{2,}(?:ый|ий|ой|ая|яя|ые|ие|ого|его|ей|ых|их)$`)
	genitive      = regexp.MustCompile(`[аяыи]$`)
	otherCase     = regexp.MustCompile(`[уюм]$`)
	andHalf       = regexp.MustCompile(`((?:[\p{L}\p{N}.,]+[ \t]+){1,4})с[ \t]+полови(?:ной|нкой)($|[^\p{L}])`)
	hedged        = regexp.MustCompile(`(^|[^\p{L}])` + hedgeWords + `\s+(?:` + hedgedWords + `)($|[^\p{L}])`)
	clauseEnd     = regexp.MustCompile(clauseEnds)
)

type spokenPart struct {
	word       string
	start, end int
}

func partsOf(text string) []spokenPart {
	spans := spokenWord.FindAllStringIndex(text, -1)
	out := make([]spokenPart, len(spans))
	for i, at := range spans {
		out[i] = spokenPart{word: strings.ReplaceAll(strings.ToLower(text[at[0]:at[1]]), "ё", "е"), start: at[0], end: at[1]}
	}
	return out
}

func (t *Tables) plain(text string) string {
	text, _ = t.spelledNumbers(strings.ReplaceAll(strings.ToLower(text), "ё", "е"))
	text = hedged.ReplaceAllString(text, "$1$2")
	text = andHalf.ReplaceAllStringFunc(text, t.withHalf)
	text, _ = t.halved(text)
	return t.sharedMeasures(text)
}

func (t *Tables) withHalf(span string) string {
	m := andHalf.FindStringSubmatch(span)
	said := strings.Fields(m[1])
	for i := len(said) - 1; i >= 0; i-- {
		value, ok := parseNumber(said[i])
		if !ok {
			value, ok = t.words.Numerals[said[i]]
		}
		if !ok {
			continue
		}
		if i < len(said)-1 && m[2] == " " {
			break
		}
		said[i] = spokenFigure(value + halfShare)
		return strings.Join(said, " ") + m[2]
	}
	return span
}

func spokenFigure(value float64) string {
	return strings.ReplaceAll(strconv.FormatFloat(value, 'f', -1, 64), ".", ",")
}

func (t *Tables) halved(text string) (string, []string) {
	parts := partsOf(text)
	var out strings.Builder
	var found []string
	copied := 0
	for i, part := range parts {
		instead, rest := t.halfOf(text, parts, i)
		if instead == "" {
			continue
		}
		out.WriteString(text[copied:part.start] + instead)
		copied = part.end
		if i+1 < len(parts) && rest == "" {
			copied = parts[i+1].start
		}
		out.WriteString(" " + rest)
		found = append(found, part.word)
	}
	out.WriteString(text[copied:])
	return out.String(), found
}

func (t *Tables) halfOf(text string, parts []spokenPart, at int) (string, string) {
	word := parts[at].word
	rest, half := strings.CutPrefix(word, halfPrefix)
	switch {
	case !half:
		return "", ""
	case rest != "":
		return t.gluedHalf(word, rest)
	case len(parts) == 1:
		return halfAsShare, ""
	case at+1 == len(parts) || strings.Trim(text[parts[at].end:parts[at+1].start], " -\t") != "":
		return "", ""
	}
	next := parts[at+1].word
	if stopWords[next] || halvedTime.MatchString(next) || t.sizePhrase(word, next) {
		return "", ""
	}
	for _, part := range parts[at+1 : min(len(parts), at+1+halfDescribed)] {
		if halvedMeasure.MatchString(part.word) {
			return halfAsFigure, ""
		}
		if otherCase.MatchString(part.word) {
			return "", ""
		}
		if !describing.MatchString(part.word) {
			break
		}
	}
	return halfAsShare, ""
}

func (t *Tables) gluedHalf(word, rest string) (string, string) {
	switch {
	case halvedMeasure.MatchString(rest):
		return halfAsFigure, rest
	case len([]rune(rest)) < halvedLeast || !genitive.MatchString(rest) || halvedTime.MatchString(rest):
	case t.sizePhrase(word) || t.vocabulary.has(word) || !t.vocabulary.has(rest):
	default:
		return halfAsShare, rest
	}
	return "", ""
}

func (t *Tables) sizePhrase(phrase ...string) bool {
	return slices.ContainsFunc(t.words.Sizes, func(row SizeRow) bool {
		return slices.ContainsFunc(row.Phrases, func(known []string) bool { return slices.Equal(known, phrase) })
	})
}

func (t *Tables) sharedMeasures(text string) string {
	parts := partsOf(text)
	var out strings.Builder
	copied := 0
	for i := 0; i < len(parts); i++ {
		factor, width := t.shareAt(parts[i:])
		if width == 0 || !measureAhead(parts[i+width:]) {
			continue
		}
		out.WriteString(text[copied:parts[i].start] + spokenFigure(factor))
		copied = parts[i+width-1].end
		i += width - 1
	}
	out.WriteString(text[copied:])
	return out.String()
}

func (t *Tables) shareAt(parts []spokenPart) (float64, int) {
	factor, width := 0.0, 0
	for _, row := range t.words.Sizes {
		if row.Kind != sizeShareKind && row.Factor != oneAndHalf {
			continue
		}
		for _, phrase := range row.Phrases {
			if len(phrase) > len(parts) || len(phrase) <= width {
				continue
			}
			same := true
			for k, word := range phrase {
				same = same && closeness(parts[k].word, word) > 0
			}
			if same {
				factor, width = row.Factor, len(phrase)
			}
		}
	}
	return factor, width
}

func measureAhead(parts []spokenPart) bool {
	for _, part := range parts[:min(len(parts), halfDescribed)] {
		if unit, ok := knownUnit(part.word); ok {
			return unit.Volumetric()
		}
		if !describing.MatchString(part.word) {
			return false
		}
	}
	return false
}

func weighsContainer(text string, at int) bool {
	from, to := 0, len(text)
	for _, edge := range clauseEnd.FindAllStringIndex(text, -1) {
		if edge[1] <= at {
			from = edge[1]
		} else if edge[0] > at {
			to = edge[0]
			break
		}
	}
	return containerPattern.MatchString(text[from:to])
}
