package portion

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	heardLeast     = 0.5
	heardAround    = 3
	heardPrecise   = 0.1
	shareTolerance = 0.01
	samePortion    = "как вчера"
	amountDivider  = ", "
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
	Each   bool
}

type hearing struct {
	wanted []string
	brand  []string
	rivals []string
}

func (t *Tables) spokenText(message string) string {
	apart, _ := t.halved(withoutSchedule(message))
	return decimalComma.ReplaceAllString(apart, "${1}.${2}")
}

func (t *Tables) Spoken(amount, name, brand string, others []string, messages ...string) string {
	read := t.ParseAmount(amount)
	if own, foreign := t.ownWords(amount, name, brand, others, messages); foreign && (read.Stated() || !strings.ContainsFunc(amount, unicode.IsLetter)) {
		return own
	}
	if !read.told() || read.Stated() || read.Kcal > 0 || read.Kcal100 > 0 || read.Nutrient.Grams > 0 || len(read.Like) > 0 {
		return amount
	}
	about := t.spokenAbout(name, brand, others, messages)
	if about == "" {
		return amount
	}
	unsaid := t.unsaidWords(amount, about)
	if len(unsaid) == 0 {
		return amount
	}
	spans := slices.DeleteFunc(spokenPattern.FindAllString(amount, -1), func(span string) bool {
		return slices.Contains(unsaid, strings.Join(words(span), " "))
	})
	left := strings.Join(spans, " ")
	if !t.ParseAmount(left).told() {
		return ""
	}
	return left
}

func (t *Tables) ownWords(amount, name, brand string, others, messages []string) (string, bool) {
	for _, message := range messages {
		_, part := fragmentAbout(t.spokenText(message), name, brand, others)
		if part == "" {
			continue
		}
		foreign := slices.ContainsFunc(Figures(amount), func(value float64) bool {
			_, ok := t.SaidOfAnother(value, name, others, message)
			return ok
		})
		own := withoutNameFigures(part, name, brand)
		if !foreign || !t.ParseAmount(own).told() {
			return "", foreign
		}
		return own, true
	}
	return "", false
}

func (t *Tables) SaidOfAnother(value float64, name string, others []string, message string) (string, bool) {
	message = t.spokenText(message)
	has := func(food string, rivals []string) bool {
		_, part := fragmentAbout(message, food, "", rivals)
		return part != "" && slices.Contains(t.Numbers(withoutNameFigures(part, food, "")), value)
	}
	if has(name, others) {
		return "", false
	}
	for i, other := range others {
		if has(other, append(slices.Delete(slices.Clone(others), i, i+1), name)) {
			return other, true
		}
	}
	return "", false
}

func withoutNameFigures(fragment, name, brand string) string {
	spans := spokenPattern.FindAllString(fragment, -1)
	marks := words(brand)
	foreign := slices.DeleteFunc(words(name), func(word string) bool { return !latin(word) })
	var kept []string
	for i, span := range spans {
		if !strings.ContainsFunc(span, unicode.IsDigit) {
			kept = append(kept, span)
			continue
		}
		var next string
		if i+1 < len(spans) {
			next = strings.ToLower(spans[i+1])
		}
		_, _, measure := measureWord(next)
		_, unit := knownUnit(next)
		named := slices.Contains(marks, strings.ToLower(span)) || slices.Contains(foreign, next)
		if !named || measure || unit {
			kept = append(kept, span)
		}
	}
	return strings.Join(kept, " ")
}

func (t *Tables) spokenAbout(name, brand string, others, messages []string) string {
	for _, message := range messages {
		if _, part := fragmentAbout(t.spokenText(message), name, brand, others); part != "" {
			return withoutNameFigures(part, name, brand)
		}
	}
	for _, message := range messages {
		if strings.TrimSpace(message) != "" {
			return t.spokenText(message)
		}
	}
	return ""
}

func (t *Tables) unsaidWords(amount, about string) []string {
	said := words(spokenSpoons(t.plain(about)))
	unitSaid := func(unit Unit) bool {
		return slices.ContainsFunc(said, func(word string) bool {
			other, ok := knownUnit(word)
			return ok && other == unit
		})
	}
	tokens := words(amount)
	measured := slices.ContainsFunc(tokens, func(word string) bool {
		unit, ok := knownUnit(word)
		return ok && unitSaid(unit)
	})
	heard := t.Numbers(about)
	near := func(value float64) bool {
		return slices.ContainsFunc(heard, func(h float64) bool { return math.Abs(h-value) < shareTolerance })
	}
	one := near(whole) || measured
	var out []string
	if _, halves := t.halved(amount); !near(halfShare) {
		out = append(out, halves...)
	}
	sizing := t.ReadSizes(tokens)
	for i, row := range sizing.Rows {
		backed := false
		switch {
		case row.Kind == sizeSameKind:
			backed = t.ReadSizes(said).Same
		case row.Kind == sizeScaleKind && row.Factor == whole:
			backed = true
		case row.Kind == sizeNumberKind && row.Factor == whole:
			backed = one
		default:
			backed = near(row.Factor)
		}
		if !backed {
			out = append(out, sizing.Found[i])
			out = append(out, strings.Fields(sizing.Found[i])...)
		}
	}
	for _, word := range tokens {
		if word == "1" && !one {
			out = append(out, word)
		}
		if unit, ok := knownUnit(word); ok && !unitSaid(unit) {
			out = append(out, word)
		}
	}
	return out
}

func (t *Tables) Heard(message, name, brand, amount string, others []string) Heard {
	message = t.spokenText(message)
	fragment, _ := fragmentAbout(message, name, brand, others)
	fragment = withoutNameFigures(fragment, name, brand)
	if fragment == "" {
		return Heard{Amount: amount}
	}
	out := Heard{Amount: amount}
	_, _, out.Each = t.PerEach(fragment)
	read := t.ParseAmount(fragment)
	switch {
	case strings.TrimSpace(amount) == "" && read.told():
		out.Amount = fragment
	case strings.TrimSpace(amount) != "" && read.Sizing.Same && !t.ParseAmount(amount).Sizing.Same:
		out.Amount += amountDivider + samePortion
	default:
		out.Amount = t.withMeasure(amount, fragment)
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
	return a.Stated() || a.Count > 0 || a.OfPack || a.Share != whole || a.Sizing.Same || a.Sizing.Scale != whole || a.Kcal > 0 || a.Kcal100 > 0 || a.Nutrient.Grams > 0
}

func fragmentAbout(message, name, brand string, others []string) (around, segment string) {
	h := hearing{wanted: contentWords(name), brand: words(brand)}
	h.rivals = rivalsOf(h.wanted, others)
	best := 0.0
	for _, part := range partPattern.Split(message, -1) {
		tokens := words(part)
		covered := coverage(tokens, h.wanted)
		if covered < heardLeast {
			continue
		}
		if rank := covered + heardPrecise*coverage(h.wanted, tokens); rank > best {
			around, segment, best = h.around(part), part, rank
		}
	}
	return around, segment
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
