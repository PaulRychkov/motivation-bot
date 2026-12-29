package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	exerciseStem   = 4
	sameRunAllowed = 2
	half           = 0.5
)

var gymNumerals = map[string]float64{
	"подход": 1, "сет": 1, "разок": 1, "разочек": 1, "разовый": 1, "одному": 1, "одним": 1, "одном": 1,
	"двум": 2, "двумя": 2, "дважды": 2, "двойку": 2, "двоечку": 2,
	"трем": 3, "тремя": 3, "трижды": 3, "тройку": 3, "троечку": 3,
	"четырем": 4, "четырьмя": 4, "четверку": 4,
	"пятью": 5, "пятерку": 5, "пятерочку": 5, "шестью": 6, "шестерку": 6, "семью": 7,
	"восемью": 8, "восьмью": 8, "восьмерку": 8, "девятью": 9,
	"десятью": 10, "десятку": 10, "десяточку": 10,
	"двадцатку": 20, "двадцатке": 20, "двадцатки": 20, "полтинник": 50, "полтинника": 50,
	"сотка": 100, "сотку": 100, "сотке": 100,
}

var (
	onceRe   = regexp.MustCompile(`(?:^|[^\p{L}])на\s+раз(?:[^\p{L}]|$)`)
	halfMore = regexp.MustCompile(`((?:[\p{L}\d]+\s+){1,2})с\s+половиной`)
)

func wordsIn(text string) []string {
	return strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func figuresSaid(text string) ([]float64, error) {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil, err
	}
	out := tables.Numbers(text)
	for _, word := range wordsIn(text) {
		if v, ok := gymNumerals[word]; ok {
			out = append(out, v)
		}
	}
	lower := strings.ToLower(text)
	if onceRe.MatchString(lower) {
		out = append(out, 1)
	}
	for _, found := range halfMore.FindAllStringSubmatch(lower, -1) {
		for _, v := range tables.Numbers(found[1]) {
			out = append(out, v+half)
		}
	}
	return out, nil
}

type figureTold struct {
	what  string
	value float64
}

func (g groupArgs) summed() int {
	plain := g
	plain.Sets = 0
	told, err := plain.told()
	if err != nil {
		return 0
	}
	return told.Sets
}

func (e exerciseArgs) listed() int {
	n := 0
	for _, d := range e.Done {
		n += max(1, d.Times)
	}
	return n
}

func (g groupArgs) figures() []figureTold {
	var out []figureTold
	add := func(what string, value float64) {
		if value != 0 {
			out = append(out, figureTold{what: what, value: math.Abs(value)})
		}
	}
	if g.Sets != g.summed() {
		add("подходы", float64(g.Sets))
	}
	for _, e := range g.Exercises {
		of := " «" + strings.TrimSpace(e.Name) + "»"
		if e.Sets != e.listed() {
			add("подходы"+of, float64(e.Sets))
		}
		add("вес"+of, e.Weight)
		add("прибавка"+of, e.AddWeight)
		run := 0
		for i, d := range e.Done {
			add("вес"+of, d.Weight)
			add("повторы"+of, float64(d.Reps))
			if d.Times > 1 {
				add("подходы"+of, float64(d.Times))
			}
			if run++; i+1 == len(e.Done) || e.Done[i+1] != d {
				if run > sameRunAllowed {
					add("подходы"+of, float64(run))
				}
				run = 0
			}
		}
	}
	return out
}

func recordedFigures(groups []tasksclient.DoneGroup, name string) []float64 {
	var out []float64
	for _, g := range groups {
		if !tasksclient.SameName(g.Name, name) {
			continue
		}
		out = append(out, float64(g.Sets))
		for _, e := range g.Exercises {
			out = append(out, float64(e.Sets), float64(e.Count()), e.Weight, float64(e.Reps))
			for _, set := range e.BySet {
				out = append(out, set.Weight, float64(set.Reps))
			}
		}
	}
	return out
}

func movedFrom(groups []tasksclient.DoneGroup, into, exercise string) string {
	from := ""
	for _, g := range groups {
		if g.Exercise(exercise) < 0 {
			continue
		}
		if tasksclient.SameName(g.Name, into) {
			return ""
		}
		from = g.Name
	}
	return from
}

func mentions(words []string, name string) bool {
	return !slices.ContainsFunc(wordsIn(name), func(part string) bool {
		stem := []rune(part)
		if len(stem) > exerciseStem {
			stem = stem[:exerciseStem]
		}
		return !slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, string(stem)) })
	})
}

func (s Scope) dayGroups(ctx context.Context, date, record string) ([]tasksclient.DoneGroup, error) {
	if s.Tasks == "" {
		return nil, nil
	}
	records, err := s.records().Records(ctx, tasksclient.RecordWorkout, date, date)
	if err != nil {
		return nil, err
	}
	var out []tasksclient.DoneGroup
	for _, r := range records {
		var w tasksclient.Workout
		if r.Date == date && (record == "" || r.ID == record) && json.Unmarshal(r.Data, &w) == nil {
			out = append(out, w.Groups...)
		}
	}
	return out, nil
}

func (s Scope) onlyHisFigures(ctx context.Context, date, record string, asked []groupArgs) error {
	said := []string{s.Asked, s.JustBefore, s.Lately}
	if s.Recognized != nil {
		said = append(said, s.Recognized())
	}
	text := strings.TrimSpace(strings.Join(said, "\n"))
	if text == "" || len(asked) == 0 {
		return nil
	}
	heard, err := figuresSaid(text)
	if err != nil {
		return err
	}
	kept, err := s.dayGroups(ctx, date, record)
	if err != nil {
		return err
	}
	words := wordsIn(text)
	var invented, moved []string
	for _, g := range asked {
		known := append(recordedFigures(kept, g.Name), heard...)
		var unheard []string
		for _, f := range g.figures() {
			if word := f.what + " " + figure(f.value); !slices.Contains(known, f.value) && !slices.Contains(unheard, word) {
				unheard = append(unheard, word)
			}
		}
		if len(unheard) > 0 {
			invented = append(invented, "«"+g.Name+"»: "+strings.Join(unheard, ", "))
		}
		for _, e := range g.Exercises {
			if from := movedFrom(kept, g.Name, e.Name); from != "" && !mentions(words, e.Name) {
				moved = append(moved, "«"+e.Name+"» записано в группе «"+from+"», а переносить в «"+g.Name+"» он не говорил — не передавай это упражнение")
			}
		}
	}
	var problems []string
	if len(invented) > 0 {
		problems = append(problems, "он этих чисел не называл — "+strings.Join(invented, "; ")+": убери их; как в программе — by_plan, как в прошлый раз — as_last")
	}
	if len(moved) > 0 {
		problems = append(problems, strings.Join(moved, "; "))
	}
	if len(problems) > 0 {
		return fmt.Errorf("не записано: %s. Остальное, что он сказал, передай снова", strings.Join(problems, ". "))
	}
	return nil
}
