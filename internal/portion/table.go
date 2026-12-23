package portion

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	stemCut        = 2
	shortStemLeast = 2
	stemLeast      = 3
	wholeWord      = 1.0
	sameStem       = 0.85
	stemLengthGap  = 1
	queryShare     = 0.5
	longWord       = 5
	commonLeast    = 4
)

type record map[string]string

func parseTable(text string) ([]record, error) {
	var header []string
	var out []record
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		cells := strings.Split(line, "\t")
		if header == nil {
			header = cells
			continue
		}
		if len(cells) != len(header) {
			return nil, fmt.Errorf("строка %q: %d колонок вместо %d", line, len(cells), len(header))
		}
		row := make(record, len(header))
		for i, name := range header {
			row[name] = cells[i]
		}
		out = append(out, row)
	}
	return out, nil
}

func (r record) number(name string) (float64, error) {
	v, err := strconv.ParseFloat(r[name], 64)
	if err != nil {
		return 0, fmt.Errorf("колонка %s: %w", name, err)
	}
	return v, nil
}

func (r record) phrases() [][]string {
	out := [][]string{contentWords(r["name_ru"]), contentWords(r["name_en"])}
	for _, alias := range strings.Split(r["aliases"], ",") {
		if w := contentWords(alias); len(w) > 0 {
			out = append(out, w)
		}
	}
	return out
}

func words(text string) []string {
	text = strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

var stopWords = map[string]bool{
	"с": true, "со": true, "на": true, "в": true, "во": true, "из": true, "по": true, "под": true, "и": true, "у": true,
	"к": true, "от": true, "для": true, "над": true, "за": true, "при": true, "или": true, "без": true, "of": true, "and": true,
	"with": true, "in": true, "the": true,
	"сверху": true, "снизу": true, "внутри": true, "снаружи": true, "поверх": true, "сбоку": true, "посередине": true, "между": true,
	"отдельно": true, "вместе": true, "рядом": true, "вперемешку": true, "еще": true, "тоже": true, "также": true, "плюс": true,
	"это": true, "этот": true, "эта": true, "там": true, "тут": true, "который": true, "которая": true, "которые": true, "которое": true,
	"был": true, "была": true, "было": true, "были": true, "просто": true, "примерно": true, "около": true, "где": true,
}

func dropStop(tokens []string) []string {
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if !stopWords[t] {
			out = append(out, t)
		}
	}
	return out
}

func contentWords(text string) []string { return dropStop(words(text)) }

func stem(word string) string {
	r := []rune(word)
	if len(r) <= stemLeast || unicode.IsDigit(r[0]) {
		return word
	}
	return string(r[:max(stemLeast, len(r)-stemCut)])
}

func closeness(a, b string) float64 {
	if a == b {
		return wholeWord
	}
	if latin(a) && latin(b) {
		if singular(a) == singular(b) {
			return sameStem
		}
		return 0
	}
	if min(len([]rune(a)), len([]rune(b))) < longWord {
		if caseVariant(a, b) {
			return sameStem
		}
		return 0
	}
	if !related(a, b) {
		return 0
	}
	sa, sb := stem(a), stem(b)
	if len([]rune(sa)) > len([]rune(sb)) {
		sa, sb = sb, sa
	}
	if strings.HasPrefix(sb, sa) && len([]rune(sb))-len([]rune(sa)) <= stemLengthGap {
		return sameStem
	}
	return 0
}

func latin(word string) bool {
	return strings.IndexFunc(word, func(r rune) bool { return r > unicode.MaxASCII }) < 0
}

func singular(word string) string {
	for _, ending := range []string{"es", "s"} {
		if cut := strings.TrimSuffix(word, ending); cut != word && len(cut) >= stemLeast {
			return strings.TrimSuffix(cut, "e")
		}
	}
	return strings.TrimSuffix(word, "e")
}

func consonants(word string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("аеиоуыэюяьъй", r) {
			return -1
		}
		return r
	}, word)
}

var caseEndings = strings.Fields("а я о е ы и у ю й ь ой ей ью ом ем ам ям ах ях ов ев ами ями ых их ого его ому ему ым им ую юю ая яя ый ий ое ее ые ие")

func caseVariant(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	common := 0
	for common < min(len(ra), len(rb)) && ra[common] == rb[common] {
		common++
	}
	ending := func(tail []rune) bool { return len(tail) == 0 || slices.Contains(caseEndings, string(tail)) }
	for cut := common; cut >= max(shortStemLeast, common-endingShared); cut-- {
		if ending(ra[cut:]) && ending(rb[cut:]) {
			return true
		}
	}
	return false
}

func related(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	common := 0
	for common < min(len(ra), len(rb)) && ra[common] == rb[common] {
		common++
	}
	return common >= commonLeast || consonants(a) == consonants(b)
}

func coverage(query, phrase []string) float64 {
	if len(query) == 0 || len(phrase) == 0 {
		return 0
	}
	total := 0.0
	for _, p := range phrase {
		best := 0.0
		for _, q := range query {
			best = max(best, closeness(q, p))
		}
		total += best
	}
	return total / float64(len(phrase))
}

func nameScore(query []string, phrases [][]string) float64 {
	best := 0.0
	for _, phrase := range phrases {
		own := coverage(query, phrase)
		if own == 0 {
			continue
		}
		queryCovered := coverage(phrase, query)
		best = max(best, own*(1-queryShare+queryShare*queryCovered))
	}
	return best
}

func containsAny(text string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}
