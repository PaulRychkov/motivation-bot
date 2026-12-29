package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const historyStart = "2000-01-01"

type pastGroup struct {
	record string
	date   string
	group  tasksclient.DoneGroup
}

func (s Scope) repeatLast(ctx context.Context, date string, asked []groupArgs, told []tasksclient.DoneGroup) (string, error) {
	if !slices.ContainsFunc(asked, func(g groupArgs) bool { return g.AsLast }) {
		return "", nil
	}
	records, err := s.workoutsBefore(ctx, date)
	if err != nil {
		return "", err
	}
	var report strings.Builder
	for i, g := range asked {
		if !g.AsLast {
			continue
		}
		last, ok := lastGroup(records, told[i].Name)
		if !ok {
			return "", fmt.Errorf("в прошлых записях группы «%s» нет: передай без as_last только то, что он назвал сейчас", told[i].Name)
		}
		done, changed, err := asLastTime(withoutWords(last.group), g, told[i])
		if err != nil {
			return "", err
		}
		told[i] = done
		report.WriteString(last.report(changed))
	}
	return report.String(), nil
}

func (s Scope) workoutsBefore(ctx context.Context, date string) ([]tasksclient.Record, error) {
	if s.Tasks == "" {
		return nil, errors.New("прошлые записи сейчас недоступны")
	}
	date = cmp.Or(date, s.today().Format(isoDay))
	day, err := time.Parse(isoDay, date)
	if err != nil {
		return nil, err
	}
	records, err := s.records().Records(ctx, tasksclient.RecordWorkout, historyStart, day.AddDate(0, 0, -1).Format(isoDay))
	records = slices.DeleteFunc(records, func(r tasksclient.Record) bool { return r.Date >= date })
	slices.SortStableFunc(records, func(a, b tasksclient.Record) int { return strings.Compare(b.Date, a.Date) })
	return records, err
}

func lastGroup(records []tasksclient.Record, name string) (pastGroup, bool) {
	for _, r := range records {
		var w tasksclient.Workout
		if json.Unmarshal(r.Data, &w) != nil || w.Status == tasksclient.WorkoutSkipped {
			continue
		}
		for _, g := range w.Groups {
			if !g.Skipped && tasksclient.SameName(g.Name, name) && (g.Sets > 0 || len(g.Exercises) > 0) {
				return pastGroup{record: r.ID, date: r.Date, group: g}, true
			}
		}
	}
	return pastGroup{}, false
}

func withoutWords(g tasksclient.DoneGroup) tasksclient.DoneGroup {
	g.Note, g.PlannedSets, g.Skipped = "", 0, false
	g.Exercises = slices.Clone(g.Exercises)
	for i := range g.Exercises {
		g.Exercises[i].Note = ""
		g.Exercises[i].BySet = slices.Clone(g.Exercises[i].BySet)
	}
	return g
}

func asLastTime(last tasksclient.DoneGroup, asked groupArgs, told tasksclient.DoneGroup) (tasksclient.DoneGroup, []string, error) {
	patch := told
	patch.Sets, patch.Exercises = asked.Sets, nil
	var changed []string
	for i, e := range asked.Exercises {
		x := told.Exercises[i]
		switch {
		case e.Weight == 0 && e.AddWeight == 0 && (len(x.BySet) > 0 || x.Sets == 0):
			if len(x.BySet) > 0 {
				changed = append(changed, x.Name+" — как назвал сейчас")
			}
		case len(x.BySet) > 0:
			return told, nil, fmt.Errorf("%s: либо done, либо weight и add_weight", x.Name)
		default:
			was := last.Exercise(x.Name)
			if was < 0 {
				return told, nil, fmt.Errorf("в прошлой записи нет упражнения «%s» (есть: %s): передай его подходы в done", x.Name, cmp.Or(exerciseNames(last), "ни одного"))
			}
			adjusted, what, err := adjust(last.Exercises[was], e)
			if err != nil {
				return told, nil, err
			}
			adjusted.Note, x = x.Note, adjusted
			changed = append(changed, what...)
		}
		patch.Exercises = append(patch.Exercises, x)
	}
	return last.Overlaid(patch), changed, nil
}

func exerciseNames(g tasksclient.DoneGroup) string {
	names := make([]string, len(g.Exercises))
	for i, e := range g.Exercises {
		names[i] = e.Name
	}
	return strings.Join(names, ", ")
}

func adjust(e tasksclient.DoneExercise, asked exerciseArgs) (tasksclient.DoneExercise, []string, error) {
	var changed []string
	e.BySet = slices.Clone(e.BySet)
	if asked.Sets > 0 && asked.Sets != e.Count() {
		if len(e.BySet) > 0 {
			if slices.ContainsFunc(e.BySet, func(s tasksclient.Set) bool { return s != e.BySet[0] }) {
				return e, nil, fmt.Errorf("%s: в прошлый раз подходы были разные, передай done по подходам", e.Name)
			}
			e.BySet = slices.Repeat(e.BySet[:1], asked.Sets)
		}
		e.Sets = asked.Sets
		changed = append(changed, e.Name+" — "+setsWord(asked.Sets))
	}
	if asked.Weight > 0 {
		setTopWeight(&e, asked.Weight)
		changed = append(changed, e.Name+" — вес "+figure(asked.Weight)+" кг")
	}
	if asked.AddWeight != 0 {
		if !weighted(e) {
			return e, append(changed, e.Name+" — веса в прошлой записи нет, прибавить не к чему"), nil
		}
		if err := addWeight(&e, asked.AddWeight); err != nil {
			return e, nil, err
		}
		changed = append(changed, fmt.Sprintf("%s %+g кг", e.Name, asked.AddWeight))
	}
	return e, changed, nil
}

func weighted(e tasksclient.DoneExercise) bool {
	return e.Weight > 0 || slices.ContainsFunc(e.BySet, func(s tasksclient.Set) bool { return s.Weight > 0 })
}

func setTopWeight(e *tasksclient.DoneExercise, weight float64) {
	if len(e.BySet) == 0 {
		e.Weight = weight
		return
	}
	top := slices.MaxFunc(e.BySet, func(a, b tasksclient.Set) int { return cmp.Compare(a.Weight, b.Weight) }).Weight
	for i := range e.BySet {
		if e.BySet[i].Weight == top {
			e.BySet[i].Weight = weight
		}
	}
	if e.Weight > 0 {
		e.Weight = weight
	}
}

func addWeight(e *tasksclient.DoneExercise, delta float64) error {
	grown := func(weight float64) (float64, error) {
		if weight+delta <= 0 {
			return 0, fmt.Errorf("%s: %s кг %+g кг — вес не может стать нулём или меньше", e.Name, figure(weight), delta)
		}
		return weight + delta, nil
	}
	var err error
	if e.Weight > 0 {
		if e.Weight, err = grown(e.Weight); err != nil {
			return err
		}
	}
	for i, set := range e.BySet {
		if set.Weight > 0 && set.Kind != tasksclient.SetWarmup {
			if e.BySet[i].Weight, err = grown(set.Weight); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p pastGroup) report(changed []string) string {
	text := "Как в прошлый раз, из записи " + shortID(p.record) + " за " + dayWords(p.date) + ": " + groupText(withoutWords(p.group)) + "."
	if len(changed) > 0 {
		text += " Изменено по его словам: " + strings.Join(changed, "; ") + "."
	}
	if lacks := lacking(p.group); len(lacks) > 0 {
		text += " В той записи нет: " + strings.Join(lacks, "; ") + ". Это осталось пустым, не додумывай."
	}
	return text + "\n"
}

func lacking(g tasksclient.DoneGroup) []string {
	var out []string
	if g.Sets == 0 {
		out = append(out, "числа подходов на группу")
	}
	if len(g.Exercises) == 0 {
		return append(out, "упражнений, весов и повторов")
	}
	for _, e := range g.Exercises {
		var missing []string
		if e.Count() == 0 {
			missing = append(missing, "числа подходов")
		}
		if !weighted(e) {
			missing = append(missing, "веса")
		}
		if e.Reps == 0 && !slices.ContainsFunc(e.BySet, func(s tasksclient.Set) bool { return s.Reps > 0 }) {
			missing = append(missing, "повторов")
		}
		if len(missing) > 0 {
			out = append(out, "у «"+e.Name+"» "+strings.Join(missing, ", "))
		}
	}
	return out
}
