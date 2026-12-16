package portion

import (
	"regexp"
	"slices"
	"strings"
)

const (
	heardLeast    = 0.5
	heardAround   = 3
	heardPrecise  = 0.1
	samePortion   = "как вчера"
	amountDivider = ", "
)

var (
	partPattern   = regexp.MustCompile(`[\n;+]|,\s*|\s(?:и|плюс)\s`)
	decimalComma  = regexp.MustCompile(`(\d),(\d)`)
	spokenPattern = regexp.MustCompile(`[\p{L}\p{N}]+(?:[.,/]\p{N}+)*%?`)
	joiningWords  = []string{"с", "со"}
)

type Heard struct {
	Amount string
	Flags  []string
}

type hearing struct {
	wanted []string
	brand  []string
	rivals []string
}

func (t *Tables) Heard(message, name, brand, amount string, others []string) Heard {
	message = decimalComma.ReplaceAllString(withoutSchedule(message), "${1}.${2}")
	fragment := fragmentAbout(message, name, brand, others)
	if fragment == "" {
		return Heard{Amount: amount}
	}
	out := Heard{Amount: amount}
	read := t.ParseAmount(fragment)
	switch {
	case strings.TrimSpace(amount) == "" && read.told():
		out.Amount = fragment
	case strings.TrimSpace(amount) != "" && read.Sizing.Same && !t.ParseAmount(amount).Sizing.Same:
		out.Amount += amountDivider + samePortion
	}
	tokens := words(fragment)
	mods, _ := t.FindModifiers(tokens)
	for _, m := range mods {
		said := slices.IndexFunc(m.Phrases, func(phrase []string) bool { return findPhrase(tokens, phrase) != phraseNoMatch })
		if said >= 0 && !m.within(name) {
			out.Flags = append(out.Flags, strings.Join(m.Phrases[said], " "))
		}
	}
	return out
}

func (a Amount) told() bool {
	return a.Stated() || a.Count > 0 || a.OfPack || a.Share != whole || a.Sizing.Same || a.Sizing.Scale != whole || a.Kcal > 0 || a.Kcal100 > 0
}

func fragmentAbout(message, name, brand string, others []string) string {
	h := hearing{wanted: contentWords(name), brand: words(brand)}
	h.rivals = rivalsOf(h.wanted, others)
	var found string
	best := 0.0
	for _, part := range partPattern.Split(message, -1) {
		tokens := words(part)
		covered := coverage(tokens, h.wanted)
		if covered < heardLeast {
			continue
		}
		if rank := covered + heardPrecise*coverage(h.wanted, tokens); rank > best {
			found, best = h.around(part), rank
		}
	}
	return found
}

func rivalsOf(wanted, others []string) []string {
	var out []string
	for _, other := range others {
		for _, word := range contentWords(other) {
			if !slices.ContainsFunc(wanted, func(own string) bool { return closeness(word, own) > 0 }) {
				out = append(out, word)
			}
		}
	}
	return out
}

func spanLike(span string, list []string) bool {
	return slices.ContainsFunc(words(span), func(token string) bool {
		return slices.ContainsFunc(list, func(w string) bool { return closeness(token, w) > 0 })
	})
}

func (h hearing) around(part string) string {
	spans := spokenPattern.FindAllString(part, -1)
	spans = slices.DeleteFunc(spans, func(span string) bool { return spanLike(span, h.brand) && !spanLike(span, h.wanted) })
	first, last := -1, -1
	for i, span := range spans {
		if !spanLike(span, h.wanted) {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	if first < 0 {
		return ""
	}
	before := h.reach(spans, first, -1)
	slices.Reverse(before)
	said := append(before, spans[first:last+1]...)
	return strings.Join(append(said, h.reach(spans, last, 1)...), " ")
}

func (h hearing) reach(spans []string, from, step int) []string {
	var taken []string
	for i := from + step; i >= 0 && i < len(spans) && len(taken) < heardAround; i += step {
		switch {
		case slices.Contains(joiningWords, strings.ToLower(spans[i])):
			return taken
		case spanLike(spans[i], h.rivals):
			return nil
		}
		taken = append(taken, spans[i])
	}
	return taken
}
