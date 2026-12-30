package logic

import (
	"encoding/json"
	"slices"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type TrainingDay struct {
	Record, Measured  *tasksclient.Record
	Detailed, Skipped bool
	Worn, Walked      bool
	Band              []string
	Groups            []tasksclient.DoneGroup
	ProgramID         string
	ProgramDay        *int
}

func (d TrainingDay) Trained() bool {
	if d.Record != nil {
		return true
	}
	return !d.Skipped && (len(d.Band) > 0 || d.Measured != nil && !d.Walked)
}

func (d *TrainingDay) AddRecord(r tasksclient.Record) {
	var done tasksclient.Workout
	if json.Unmarshal(r.Data, &done) != nil {
		return
	}
	switch {
	case done.Status == tasksclient.WorkoutSkipped:
		d.Skipped = true
	case done.Status == tasksclient.WorkoutMeasured && len(done.Groups) == 0:
		d.Measured = &r
	default:
		d.Record = &r
		d.Groups = append(d.Groups, done.Groups...)
		if done.ProgramDay != nil {
			d.ProgramID, d.ProgramDay = done.ProgramID, done.ProgramDay
		}
		d.Detailed = d.Detailed || slices.ContainsFunc(done.Groups, func(g tasksclient.DoneGroup) bool { return !g.Skipped })
	}
}

func (d *TrainingDay) AddBandWorkout(exercise, seen string) {
	d.Worn = true
	if !TrainingSession(HealthSession{Kind: PhoneWorkout, Exercise: exercise}) {
		d.Walked = true
		return
	}
	if !slices.Contains(d.Band, seen) {
		d.Band = append(d.Band, seen)
	}
}

type GroupSets struct {
	Name    string `json:"name"`
	Sets    int    `json:"sets,omitempty"`
	Unnamed bool   `json:"unnamed,omitempty"`
	Absent  bool   `json:"absent,omitempty"`
	open    bool
}

func groupAt(list []GroupSets, name string) int {
	return slices.IndexFunc(list, func(g GroupSets) bool { return tasksclient.SameName(g.Name, name) })
}

func DoneSets(groups []tasksclient.DoneGroup) []GroupSets {
	var out []GroupSets
	for _, g := range groups {
		if g.Skipped {
			continue
		}
		at := groupAt(out, g.Name)
		if at < 0 {
			at, out = len(out), append(out, GroupSets{Name: g.Name})
		}
		out[at].Sets += g.Sets
		out[at].Unnamed = out[at].Unnamed || g.Sets == 0
		out[at].open = out[at].open || g.OpenEnded()
	}
	return out
}

func ProgramDayFor(program tasksclient.Program, programID string, d TrainingDay) int {
	if d.ProgramDay != nil && d.ProgramID == programID && *d.ProgramDay >= 0 && *d.ProgramDay < len(program.Days) {
		return *d.ProgramDay
	}
	best, most := -1, 0
	done := DoneSets(d.Groups)
	for i, day := range program.Days {
		fits := 0
		for _, g := range day.Groups {
			if groupAt(done, g.Name) >= 0 {
				fits++
			}
		}
		if fits > most {
			best, most = i, fits
		}
	}
	return best
}

type ProgramMatch struct {
	Title   string      `json:"title,omitempty"`
	Plan    []GroupSets `json:"-"`
	Planned int         `json:"planned_sets,omitempty"`
	Done    int         `json:"done_sets,omitempty"`
	Missing []GroupSets `json:"missing,omitempty"`
	Extra   []GroupSets `json:"extra,omitempty"`
	Unnamed []string    `json:"sets_not_named,omitempty"`
}

func CompareWithProgram(program tasksclient.Program, index int, groups []tasksclient.DoneGroup) ProgramMatch {
	var m ProgramMatch
	done := DoneSets(groups)
	if index < 0 || index >= len(program.Days) {
		m.Extra = done
		return m
	}
	m.Title = program.Days[index].Title
	for _, g := range program.Days[index].Groups {
		want := plannedSets(g, groups)
		at := groupAt(done, g.Name)
		if at < 0 {
			m.Plan = append(m.Plan, GroupSets{Name: g.Name, Sets: want})
			m.Planned += max(want, 1)
			m.Missing = append(m.Missing, GroupSets{Name: g.Name, Sets: want, Absent: true})
			continue
		}
		got := done[at]
		done = slices.Delete(done, at, at+1)
		if got.Unnamed || got.open && got.Sets < want {
			m.Unnamed = append(m.Unnamed, g.Name)
			continue
		}
		m.Plan = append(m.Plan, GroupSets{Name: g.Name, Sets: want})
		m.Planned += max(want, 1)
		m.Done += min(got.Sets, max(want, 1))
		switch {
		case got.Sets < want:
			m.Missing = append(m.Missing, GroupSets{Name: g.Name, Sets: want - got.Sets})
		case got.Sets > want && want > 0:
			m.Extra = append(m.Extra, GroupSets{Name: g.Name, Sets: got.Sets - want})
		}
	}
	m.Extra = append(m.Extra, done...)
	return m
}

func plannedSets(g tasksclient.PlannedGroup, recorded []tasksclient.DoneGroup) int {
	want := g.Sets
	for _, r := range recorded {
		if tasksclient.SameName(r.Name, g.Name) && r.PlannedSets > 0 {
			want = r.PlannedSets
		}
	}
	return want
}
