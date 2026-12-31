package logic

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	TrainingWeekDays = 7
	idleGroupsNamed  = 4
)

type TrainingFacts struct {
	ProgramID string
	Program   tasksclient.Program
	Days      map[string]*TrainingDay
	Planned   map[string]bool
	PlanKnown bool
}

type TrainingReview struct {
	Gap  string        `json:"no_data,omitempty"`
	Rest bool          `json:"rest_by_plan,omitempty"`
	Day  *DayTraining  `json:"day,omitempty"`
	Week *TrainingWeek `json:"week,omitempty"`

	open bool
}

type DayTraining struct {
	Recorded bool `json:"sets_recorded"`
	ProgramMatch
}

type TrainingWeek struct {
	ThroughYesterday bool     `json:"through_yesterday,omitempty"`
	Trained          int      `json:"trained"`
	Planned          int      `json:"planned,omitempty"`
	Unrecorded       int      `json:"without_sets,omitempty"`
	Idle             []string `json:"groups_without_load,omitempty"`
}

func unknownSport(events []EventLine) bool {
	return slices.ContainsFunc(events, func(e EventLine) bool { return e.Sport && e.Outcome == OutcomeUnknown })
}

func trainedOnReportDay(in DayReportInput, r DayReport) bool {
	happened := slices.ContainsFunc(r.Events, func(e EventLine) bool { return e.Sport && e.Outcome == OutcomeHappened })
	return happened || r.SportMinutes > 0 || r.toldDone || in.recordedTraining(in.Date)
}

func (in DayReportInput) recordedTraining(date string) bool {
	if in.Training == nil {
		return false
	}
	day := in.Training.Days[date]
	return day != nil && day.Trained()
}

func (in DayReportInput) lastTraining(loc *time.Location) *time.Time {
	latest := in.LastWorkout
	if in.Training == nil {
		return latest
	}
	for date := range in.Training.Days {
		at, err := time.ParseInLocation("2006-01-02", date, loc)
		if err == nil && date < in.Date && in.recordedTraining(date) && (latest == nil || at.After(*latest)) {
			latest = &at
		}
	}
	return latest
}

func reviewTraining(in DayReportInput, r DayReport, gap string) *TrainingReview {
	trained := trainedOnReportDay(in, r)
	out := &TrainingReview{Gap: gap, open: in.DayOpen}
	f := in.Training
	if f != nil {
		day := f.Days[in.Date]
		if !trained {
			out.Rest = f.PlanKnown && !f.Planned[in.Date] && (day == nil || !day.Skipped) &&
				!slices.ContainsFunc(r.Events, func(e EventLine) bool { return e.Sport })
		} else if len(f.Program.Days) > 0 {
			out.Day = dayTraining(*f, day)
		}
	}
	if f != nil {
		out.Week = trainingWeek(*f, in.Date, trained, out.Gap != "")
	}
	if out.Gap == "" && out.Day == nil && out.Week == nil {
		return nil
	}
	return out
}

func dayTraining(f TrainingFacts, day *TrainingDay) *DayTraining {
	if day == nil || !day.Detailed {
		return &DayTraining{}
	}
	return &DayTraining{Recorded: true, ProgramMatch: CompareWithProgram(f.Program, ProgramDayFor(f.Program, f.ProgramID, *day), day.Groups)}
}

func trainingWeek(f TrainingFacts, date string, trained, unresolved bool) *TrainingWeek {
	end, err := time.Parse("2006-01-02", date)
	if err != nil {
		return nil
	}
	week := &TrainingWeek{ThroughYesterday: unresolved}
	if unresolved {
		end = end.AddDate(0, 0, -1)
	}
	var done []GroupSets
	for back := TrainingWeekDays - 1; back >= 0; back-- {
		key := end.AddDate(0, 0, -back).Format("2006-01-02")
		if f.Planned[key] {
			week.Planned++
		}
		day := f.Days[key]
		if !(day != nil && day.Trained()) && !(key == date && trained) {
			continue
		}
		week.Trained++
		if day == nil || !day.Detailed {
			week.Unrecorded++
			continue
		}
		done = append(done, DoneSets(day.Groups)...)
	}
	if week.Trained > week.Unrecorded {
		week.Idle = idleGroups(f.Program, done)
	}
	if week.Trained == 0 && week.Planned == 0 && len(f.Program.Days) == 0 {
		return nil
	}
	return week
}

func idleGroups(program tasksclient.Program, done []GroupSets) []string {
	var out []string
	for _, day := range program.Days {
		for _, g := range day.Groups {
			named := func(name string) bool { return tasksclient.SameName(name, g.Name) }
			if groupAt(done, g.Name) < 0 && !slices.ContainsFunc(out, named) {
				out = append(out, g.Name)
			}
		}
	}
	return out
}

func (t *TrainingReview) lines() []string {
	if t == nil {
		return nil
	}
	var out []string
	switch {
	case t.Gap != "":
		out = append(out, t.Gap)
	case t.Day != nil:
		out = append(out, t.Day.words())
	}
	if t.Week == nil {
		return out
	}
	week := t.Week.without(t.Day).words(t.Day != nil && !t.Day.Recorded)
	if t.Rest {
		day := "Сегодня"
		if !t.open {
			day = "В этот день"
		}
		week = day + " по плану без тренировки. " + week
	}
	return append(out, week)
}

func (d DayTraining) words() string {
	switch {
	case !d.Recorded:
		return "Состав тренировки не записан, с планом сверить нечего"
	case d.Title == "":
		return "Тренировка не по дням программы: " + setsList(d.Extra)
	}
	line := "По программе «" + ShortText(d.Title, maxLabelRunes) + "»"
	var absent, short []GroupSets
	for _, g := range d.Missing {
		if g.Absent {
			absent = append(absent, GroupSets{Name: g.Name})
		} else {
			short = append(short, g)
		}
	}
	sets := strconv.Itoa(d.Done) + " из " + texts.Count(d.Planned, "подхода", "подходов", "подходов")
	switch {
	case d.Planned == 0:
		line += ": группы были, подходы не названы"
	case len(d.Missing) == 0 && len(d.Unnamed) == 0:
		line += " сделано всё, " + sets
	default:
		line += ": " + sets
	}
	var facts []string
	if len(absent) > 0 {
		facts = append(facts, "не было: "+setsList(absent))
	}
	if len(short) > 0 {
		var less []string
		for _, g := range short {
			less = append(less, strings.ToLower(g.Name)+" на "+strconv.Itoa(g.Sets))
		}
		facts = append(facts, "меньше плана: "+strings.Join(less, ", "))
	}
	if len(d.Unnamed) > 0 && d.Planned > 0 {
		facts = append(facts, "подходы не названы: "+strings.ToLower(strings.Join(d.Unnamed, ", ")))
	}
	if len(d.Extra) > 0 {
		facts = append(facts, "сверх: "+setsList(d.Extra))
	}
	return strings.Join(append([]string{line}, facts...), "; ")
}

func setsList(groups []GroupSets) string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		word := strings.ToLower(g.Name)
		if g.Sets > 0 {
			word += " " + strconv.Itoa(g.Sets)
		}
		out = append(out, word)
	}
	return strings.Join(out, ", ")
}

func (w TrainingWeek) without(day *DayTraining) TrainingWeek {
	if day != nil {
		w.Idle = slices.DeleteFunc(slices.Clone(w.Idle), func(name string) bool { return groupAt(day.Missing, name) >= 0 })
	}
	return w
}

func (d *DayTraining) cutShort() bool {
	return d != nil && d.Recorded && d.Planned > 0 && len(d.Unnamed) == 0 && len(d.Extra) == 0 && d.Done*2 < d.Planned
}

func (d *DayTraining) absent() []string {
	var out []string
	for _, g := range d.Missing {
		if g.Absent {
			out = append(out, strings.ToLower(g.Name))
		}
	}
	return out
}

func (w TrainingWeek) words(todayUnrecordedSaid bool) string {
	line := "Тренировок за 7 дней"
	if w.ThroughYesterday {
		line = "Тренировок за 7 дней до сегодня"
	}
	line += ": " + strconv.Itoa(w.Trained)
	if w.Planned > 0 {
		line += ", по плану " + strconv.Itoa(w.Planned)
	}
	idle := strings.ToLower(strings.Join(w.Idle[:min(len(w.Idle), idleGroupsNamed)], ", "))
	if more := len(w.Idle) - idleGroupsNamed; more > 0 {
		idle += " и ещё " + strconv.Itoa(more)
	}
	switch {
	case w.Trained > 0 && w.Unrecorded == w.Trained:
		if w.Trained > 1 || !todayUnrecordedSaid {
			line += ". Упражнения не записаны ни у одной"
		}
	case idle != "" && w.Unrecorded > 0:
		line += fmt.Sprintf(". Упражнения записаны у %d из %d, там нет: %s; ещё %d не описаны", w.Trained-w.Unrecorded, w.Trained, idle, w.Unrecorded)
	case idle != "":
		line += ". Без нагрузки: " + idle
	case w.Unrecorded > 0:
		line += fmt.Sprintf(". Упражнения записаны у %d из %d", w.Trained-w.Unrecorded, w.Trained)
	}
	return line
}
