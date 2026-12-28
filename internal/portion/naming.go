package portion

import (
	"slices"
	"strings"
)

const (
	itemMatchMoreThan = 0.5
	ownShare          = 0.1
)

func Mentioned(name, text string) bool {
	return coverage(contentWords(text), contentWords(name)) >= sameStem
}

func (t *Tables) MarkedIn(name, said string) bool {
	_, own := t.FindModifiers(contentWords(said))
	return len(own) == 0 || coverage(contentWords(name), own) >= sameStem || WordsOfMark(name, strings.Join(t.Unknown(said), " ")) != ""
}

func (t *Tables) MarkByName(name, said string) string {
	unknown := slices.DeleteFunc(t.Unknown(name), t.vocabulary.misspelt)
	return WordsOfMark(said, strings.Join(unknown, " "))
}

func WordsOfMark(text, brand string) string {
	marks := contentWords(brand)
	var out []string
	for _, word := range words(text) {
		if !slices.Contains(out, word) && slices.ContainsFunc(marks, func(mark string) bool { return closeness(word, mark) >= sameStem }) {
			out = append(out, word)
		}
	}
	return strings.Join(out, " ")
}

func OnlyNamed(amount, name, brand string) bool {
	within := func(names []string) func(string) bool {
		return func(word string) bool {
			return slices.ContainsFunc(names, func(other string) bool { return closeness(word, other) >= sameStem })
		}
	}
	said, brandWords := words(amount), words(brand)
	known := within(append(words(name), brandWords...))
	return slices.ContainsFunc(said, within(brandWords)) && !slices.ContainsFunc(said, func(word string) bool { return !known(word) })
}

func kindWords(text string) []string {
	all := contentWords(text)
	tables, err := loadTables()
	if err != nil {
		return all
	}
	sizes := tables.SizeNames(text)
	kept := slices.DeleteFunc(slices.Clone(all), func(word string) bool { return slices.Contains(sizes, word) })
	if len(kept) == 0 {
		return all
	}
	return kept
}

func SameProduct(was, now, brand string) bool {
	ownOf := func(name string) []string {
		return slices.DeleteFunc(kindWords(name), func(word string) bool { return mentions(word, brand) })
	}
	before, after := ownOf(was), ownOf(now)
	if len(before) == 0 || len(after) == 0 {
		return len(before) == len(after)
	}
	return coverage(before, after) > itemMatchMoreThan
}

func Refines(name, known string) bool {
	return coverage(contentWords(name), contentWords(known)) >= sameStem
}

func Named(names []string, query string) (int, bool) {
	wanted, kind := contentWords(query), kindWords(query)
	best, bestScore := -1, 0.0
	for i, name := range names {
		phrase := contentWords(name)
		named := coverage(kindWords(name), kind)
		if named <= itemMatchMoreThan {
			continue
		}
		if score := named + ownShare*coverage(wanted, phrase); score > bestScore {
			best, bestScore = i, score
		}
	}
	return best, best >= 0
}
