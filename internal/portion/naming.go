package portion

import (
	"slices"
)

const (
	itemMatchMoreThan = 0.5
	ownShare          = 0.1
)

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
