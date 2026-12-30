package portion

import "strings"

func (t *Tables) Unfamiliar(name string) string {
	name, _ = t.halved(name)
	for _, w := range contentWords(name) {
		if len([]rune(w)) < stemLeast || strings.ContainsAny(w, "0123456789") || adjective(w) {
			continue
		}
		if t.vocabulary.has(w) {
			return ""
		}
		return w
	}
	return ""
}
