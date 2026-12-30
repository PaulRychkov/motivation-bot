package tools

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	sameWeightShare = 0.3
	sameEnergyShare = 0.25
	spelledLeast    = 5
	agreedNote      = "Оценено заново, новая оценка совпала с прежней в пределах точности, число оставлено: %s."
)

var spelledWord = regexp.MustCompile(`\p{L}+`)

func keepAgreed(rows []foodRow) []string {
	var kept []string
	for i := range rows {
		r := &rows[i]
		if !r.again || r.before == nil || r.item.Appraisal == nil || !agreed(*r.before, *r.item.Appraisal) {
			continue
		}
		was := *r.before
		r.item.Appraisal, r.judged = &was, false
		kept = append(kept, r.item.Name)
	}
	if len(kept) == 0 {
		return nil
	}
	return []string{fmt.Sprintf(agreedNote, strings.Join(kept, "; "))}
}

func agreed(was, now models.Appraisal) bool {
	within := func(a, b, share float64) bool { return b > 0 && math.Abs(a-b) <= share*b }
	return within(now.Grams, was.Grams, sameWeightShare) && within(now.Grams*now.Kcal, was.Grams*was.Kcal, sameEnergyShare)
}

func (s Scope) unfamiliar(name string) string {
	tables, err := portion.DefaultTables()
	if err != nil {
		return ""
	}
	return brand.Written(tables.Unfamiliar(name), s.toldAbout())
}

func (s Scope) markHeSaid(mark, name string) string {
	if brand.Written(mark, s.toldAbout()) != "" {
		return mark
	}
	if own := s.unfamiliar(name); own != "" {
		return own
	}
	for _, word := range spelledWord.FindAllString(mark, -1) {
		if brand.Written(word, name) != "" {
			return mark
		}
	}
	return ""
}

func (s Scope) asHeCalls(name, mark string) string {
	if strings.TrimSpace(mark) == "" {
		return name
	}
	said := s.toldAbout()
	heard := portion.ContentWords(said)
	return spelledWord.ReplaceAllStringFunc(name, func(word string) string {
		lower := strings.ReplaceAll(strings.ToLower(word), "ё", "е")
		if len([]rune(word)) < spelledLeast || slices.Contains(heard, lower) || brand.Written(mark, word) == "" {
			return word
		}
		if own := brand.Written(word, said); own != "" {
			return own
		}
		return word
	})
}
