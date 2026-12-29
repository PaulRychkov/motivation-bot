package tasksclient

import (
	"slices"
	"strings"
)

func SameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func (e DoneExercise) Count() int { return max(e.Sets, len(e.BySet)) }

func (e DoneExercise) openEnded() bool { return e.Sets == 0 || e.Partial && e.Sets <= len(e.BySet) }

func (g DoneGroup) OpenEnded() bool {
	if g.Skipped {
		return false
	}
	return g.Sets == 0 || g.Partial || slices.ContainsFunc(g.Exercises, DoneExercise.openEnded) && g.Sets <= exerciseSets(g.Exercises)
}

func (g DoneGroup) Without(names []string) DoneGroup {
	out, gone := g, 0
	out.Exercises = []DoneExercise{}
	for _, e := range g.Exercises {
		if slices.ContainsFunc(names, func(name string) bool { return SameName(name, e.Name) }) {
			gone += e.Count()
			continue
		}
		out.Exercises = append(out.Exercises, e)
	}
	if gone > 0 {
		out.Sets = max(g.Sets-gone, exerciseSets(out.Exercises))
	}
	return out
}

func (e DoneExercise) Figured() bool { return e.Count() > 0 || e.Weight > 0 || e.Reps > 0 }

func (g DoneGroup) Exercise(name string) int {
	return slices.IndexFunc(g.Exercises, func(e DoneExercise) bool { return SameName(e.Name, name) })
}

func exerciseSets(list []DoneExercise) int {
	total := 0
	for _, e := range list {
		total += e.Count()
	}
	return total
}

func (g DoneGroup) Overlaid(told DoneGroup) DoneGroup {
	out := g
	out.Name, out.Skipped = told.Name, told.Skipped
	out.Exercises = append([]DoneExercise{}, g.Exercises...)
	replacedBefore, replacedNow := 0, 0
	for _, e := range told.Exercises {
		at := out.Exercise(e.Name)
		switch {
		case at < 0:
			out.Exercises = append(out.Exercises, e)
		case e.Figured():
			if before := out.Exercises[at].Count(); before > 0 {
				replacedBefore, replacedNow = replacedBefore+before, replacedNow+e.Count()
			}
			out.Exercises[at] = e
		default:
			if e.Note != "" {
				out.Exercises[at].Note = e.Note
			}
			out.Exercises[at].Partial = out.Exercises[at].Partial || e.Partial
		}
	}
	total := told.Sets > 0 && (len(told.Exercises) == 0 || told.Sets > exerciseSets(told.Exercises))
	switch {
	case total:
		out.Sets = told.Sets
		if exerciseSets(out.Exercises) > told.Sets {
			out.Exercises = append([]DoneExercise{}, told.Exercises...)
		}
	default:
		out.Sets = max(g.Sets-replacedBefore+replacedNow, exerciseSets(out.Exercises))
	}
	out.Partial = told.Partial || (g.Partial && !total)
	if told.Note != "" {
		out.Note = told.Note
	}
	return out
}
