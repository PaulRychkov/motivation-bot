package talk

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	stemRunes      = 5
	leastWords     = 4
	sameSentence   = 0.75
	repeatedWords  = 0.6
	forbiddenSince = 24 * time.Hour
)

var (
	sentenceRe  = regexp.MustCompile(`[^.!?\n]+(?:[.!?]+|\n|$)`)
	numberDotRe = regexp.MustCompile(`(\d)[.,](\d)`)
	forbidRe    = regexp.MustCompile(`(?i)(?:не\s+(?:надо|нужно|задавай|спрашивай)|прекрати|хватит|перестань|без|никаких)[^.!?\n]{0,60}(?:вопрос|спрашив|уточн)`)
	questionsRe = regexp.MustCompile(`(?i)вопрос`)
	internalRe  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:инструмент\p{L}*|тайм-?аут\p{L}*|timeout|api|json|http|сервер\p{L}*\s+(?:не\s+)?отв\p{L}*|внутренн\p{L}*\s+ошибк\p{L}*|internal\s+server\s+error|sqlite\d?|postgres\p{L}*|core\s+\d{3})(?:[^\p{L}]|$)`)
)

const decimalMark = "․"

func Sentences(text string) []string {
	safe := numberDotRe.ReplaceAllString(text, "${1}"+decimalMark+"${2}")
	var out []string
	for _, part := range sentenceRe.FindAllString(safe, -1) {
		if part = strings.TrimSpace(strings.ReplaceAll(part, decimalMark, ".")); part != "" {
			out = append(out, part)
		}
	}
	return out
}

type thought struct {
	stems   map[string]bool
	numbers string
}

func think(sentence string) thought {
	t := thought{stems: map[string]bool{}}
	var numbers []string
	for _, word := range strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(sentence), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if unicode.IsDigit([]rune(word)[0]) {
			numbers = append(numbers, word)
			continue
		}
		runes := []rune(word)
		t.stems[string(runes[:min(len(runes), stemRunes)])] = true
	}
	t.numbers = strings.Join(numbers, " ")
	return t
}

func (t thought) same(o thought) bool {
	if len(t.stems) < leastWords || len(o.stems) < leastWords || t.numbers != o.numbers {
		return false
	}
	common := 0
	for s := range t.stems {
		if o.stems[s] {
			common++
		}
	}
	return float64(common) >= sameSentence*float64(min(len(t.stems), len(o.stems)))
}

type Memory struct {
	said []thought
}

func Remember(texts ...string) Memory {
	var m Memory
	for _, text := range texts {
		for _, s := range Sentences(text) {
			m.said = append(m.said, think(s))
		}
	}
	return m
}

func (m Memory) knows(sentence string) bool {
	t := think(sentence)
	for _, s := range m.said {
		if t.same(s) {
			return true
		}
	}
	return false
}

func (m Memory) Repeats(draft string) bool {
	total, known := 0, 0
	for _, s := range Sentences(draft) {
		words := len(strings.Fields(s))
		total += words
		if m.knows(s) {
			known += words
		}
	}
	return total > 0 && float64(known) >= repeatedWords*float64(total)
}

func (m Memory) Fresh(draft string) string {
	return keep(draft, func(s string) bool { return !m.knows(s) })
}

func Asks(sentence string) bool { return strings.HasSuffix(strings.TrimSpace(sentence), "?") }

func WithoutQuestions(draft string) string {
	return keep(draft, func(s string) bool { return !Asks(s) })
}

func WithoutInternals(draft string) string {
	return keep(draft, func(s string) bool { return !internalRe.MatchString(s) })
}

func keep(draft string, fits func(string) bool) string {
	dropped := false
	var lines []string
	for _, line := range strings.Split(draft, "\n") {
		var kept []string
		for _, s := range Sentences(line) {
			if fits(s) {
				kept = append(kept, s)
			} else {
				dropped = true
			}
		}
		lines = append(lines, strings.Join(kept, " "))
	}
	if !dropped {
		return draft
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

var blankLines = regexp.MustCompile(`\n{3,}`)

type Said struct {
	At   time.Time
	Text string
}

type Wishes struct {
	NoQuestions bool
}

func Listen(now time.Time, user []Said) Wishes {
	var w Wishes
	for _, s := range user {
		if now.Sub(s.At) <= forbiddenSince && forbidRe.MatchString(s.Text) {
			w.NoQuestions = true
		}
	}
	return w
}

type Guard struct {
	Asked  string
	Memory Memory
	Wishes Wishes
}

func (g Guard) userAsks() bool { return strings.Contains(g.Asked, "?") }

func (g Guard) MayNotAsk() bool {
	return g.Wishes.NoQuestions && (forbidRe.MatchString(g.Asked) || !questionsRe.MatchString(g.Asked))
}

func (g Guard) Remarks(draft string) []string {
	var out []string
	if !g.userAsks() && g.Memory.Repeats(draft) {
		out = append(out, "Это ты Павлу уже писал, и его это не устроило. Не повторяй: выполни просьбу инструментом или напиши по-новому и короче.")
	}
	if g.MayNotAsk() && strings.Contains(draft, "?") {
		out = append(out, "Павел запретил задавать вопросы. Реши сам и напиши результат.")
	}
	if internalRe.MatchString(draft) {
		out = append(out, "Павлу не нужно знать про инструменты и внутренние сбои: напиши, что с его просьбой, обычными словами.")
	}
	return out
}

func (g Guard) Settle(final, done string) string {
	text := final
	if !g.userAsks() {
		text = g.Memory.Fresh(text)
	}
	text = WithoutInternals(text)
	if g.MayNotAsk() {
		text = WithoutQuestions(text)
	}
	if strings.TrimSpace(text) != "" {
		return text
	}
	return done
}
