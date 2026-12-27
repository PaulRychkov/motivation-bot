package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	featureSport   = "sport"
	featureSurvey  = "sport.survey"
	featureWeights = "sport.weights"

	typeStrength = "strength"

	groupsWithoutPlan = 8
	exercisesKept     = 12
)

func workoutSubject(record string) string { return forms.KindWorkout + ":" + record }

func (a *App) location(p models.ChatProfile) *time.Location {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

func dayMonth(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.Format("02.01")
}

func workoutWhen(date string, w tasksclient.Workout, loc *time.Location) string {
	when := dayMonth(date)
	if w.StartedAt == nil {
		return when
	}
	when += ", " + w.StartedAt.In(loc).Format("15:04")
	if w.EndedAt != nil {
		when += "–" + w.EndedAt.In(loc).Format("15:04")
	}
	return when
}

func decodeWorkout(r tasksclient.Record) (tasksclient.Workout, error) {
	var w tasksclient.Workout
	if err := json.Unmarshal(r.Data, &w); err != nil {
		return w, fmt.Errorf("тренировка %s: %w", r.ID, err)
	}
	return w, nil
}

func (a *App) workoutForm(ctx context.Context, loc *time.Location, date, id string, w tasksclient.Workout, named []tasksclient.DoneGroup) (*forms.Workout, error) {
	features, err := a.Tasks.Features(ctx)
	if err != nil {
		return nil, err
	}
	summary, err := a.Tasks.SportSummary(ctx)
	if err != nil {
		return nil, err
	}
	known, err := a.Tasks.Exercises(ctx)
	if err != nil {
		return nil, err
	}
	f := &forms.Workout{Record: id, Date: date, When: workoutWhen(date, w, loc), NoWeights: !features[featureWeights], Catalog: map[string][]forms.Exercise{}}
	shelf := map[string][]forms.Exercise{}
	for _, g := range known {
		shelf[strings.ToLower(g.Group)] = exercisesOf(g)
	}
	day, title, program, index := plannedDay(summary, date, w, named)
	if day != nil {
		f.Title, f.ProgramID, f.ProgramDay = title, program, index
		for _, g := range day.Groups {
			f.Groups = append(f.Groups, forms.Group{Name: g.Name, Planned: g.Sets, Exercises: withPlanned(g, shelf[strings.ToLower(g.Name)])})
		}
	}
	for i, g := range known {
		switch {
		case f.Has(g.Group):
		case day == nil && i < groupsWithoutPlan:
			f.Groups = append(f.Groups, forms.Group{Name: g.Group, Exercises: shelf[strings.ToLower(g.Group)]})
		default:
			f.Others = append(f.Others, g.Group)
			f.Catalog[g.Group] = shelf[strings.ToLower(g.Group)]
		}
	}
	fillWorkout(f, w.Groups)
	return f, nil
}

func plannedDay(summary tasksclient.SportSummary, date string, w tasksclient.Workout, named []tasksclient.DoneGroup) (*tasksclient.ProgramDay, string, string, *int) {
	if summary.Program == nil {
		return nil, "", "", nil
	}
	var program tasksclient.Program
	if json.Unmarshal(summary.Program.Data, &program) != nil {
		return nil, "", "", nil
	}
	index := -1
	if w.ProgramDay != nil && w.ProgramID == summary.Program.ID {
		index = *w.ProgramDay
	} else if w.Type == "" || w.Type == typeStrength {
		for _, planned := range summary.Planned {
			if planned.Date >= date {
				index = planned.ProgramDay
				break
			}
		}
	}
	if w.Type == "" || w.Type == typeStrength {
		index = fittingDay(program.Days, index, named)
	}
	if index < 0 || index >= len(program.Days) {
		return nil, "", "", nil
	}
	return &program.Days[index], program.Days[index].Title, summary.Program.ID, &index
}

func fittingDay(days []tasksclient.ProgramDay, planned int, named []tasksclient.DoneGroup) int {
	best, most := planned, dayFits(days, planned, named)
	for i := range days {
		if n := dayFits(days, i, named); n > most {
			best, most = i, n
		}
	}
	return best
}

func dayFits(days []tasksclient.ProgramDay, index int, named []tasksclient.DoneGroup) int {
	if index < 0 || index >= len(days) {
		return 0
	}
	fits := 0
	for _, g := range named {
		if g.Skipped {
			continue
		}
		for _, p := range days[index].Groups {
			if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(g.Name)) {
				fits++
				break
			}
		}
	}
	return fits
}

func exercisesOf(g tasksclient.ExerciseGroup) []forms.Exercise {
	out := make([]forms.Exercise, 0, min(len(g.Exercises), exercisesKept))
	for _, e := range g.Exercises[:min(len(g.Exercises), exercisesKept)] {
		x := forms.Exercise{Name: e.Name}
		if e.Last != nil {
			x.Weight, x.Reps = e.Last.Weight, e.Last.Reps
			if e.Last.Weight > 0 {
				x.Last = fmt.Sprintf("%s: %s", dayMonth(e.Last.Date), forms.Figures(e.Last.Weight, e.Last.Reps))
			}
		}
		out = append(out, x)
	}
	return out
}

func withPlanned(g tasksclient.PlannedGroup, shelf []forms.Exercise) []forms.Exercise {
	out := make([]forms.Exercise, 0, len(g.Exercises)+len(shelf))
	used := map[string]bool{}
	for _, e := range g.Exercises {
		x := forms.Exercise{Name: e.Name, Weight: e.Weight}
		for _, s := range shelf {
			if strings.EqualFold(s.Name, e.Name) {
				x = s
			}
		}
		used[strings.ToLower(e.Name)] = true
		out = append(out, x)
	}
	for _, s := range shelf {
		if !used[strings.ToLower(s.Name)] {
			out = append(out, s)
		}
	}
	return out
}

func fillWorkout(f *forms.Workout, groups []tasksclient.DoneGroup) {
	for _, g := range groups {
		if g.Skipped {
			f.Omit(g.Name)
			continue
		}
		done := forms.Group{Name: g.Name, Sets: g.Sets, Partial: g.Partial, Note: g.Note}
		for _, e := range g.Exercises {
			x := forms.Exercise{Name: e.Name, Sets: e.Sets, Weight: e.Weight, Reps: e.Reps, Partial: e.Partial, Note: e.Note}
			for _, s := range e.BySet {
				x.BySet = append(x.BySet, forms.Set(s))
			}
			done.Exercises = append(done.Exercises, x)
		}
		f.Fill(done)
	}
}

func (a *App) saveWorkout(ctx context.Context, f *forms.Workout) error {
	data := map[string]any{}
	var kept tasksclient.Workout
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, f.Date, f.Date)
	if err != nil {
		return err
	}
	for _, r := range records {
		if r.ID == f.Record {
			if err := json.Unmarshal(r.Data, &data); err != nil {
				return fmt.Errorf("тренировка %s: %w", r.ID, err)
			}
			if kept, err = decodeWorkout(r); err != nil {
				return err
			}
		}
	}
	groups := []tasksclient.DoneGroup{}
	names := []string{}
	for i, g := range f.Done() {
		names = append(names, strings.ToLower(g.Name))
		done := tasksclient.DoneGroup{Name: g.Name, Order: i + 1, PlannedSets: g.Planned, Sets: g.Total(), Exercises: []tasksclient.DoneExercise{}, Partial: g.Partial, Note: g.Note}
		for _, e := range g.DoneExercises() {
			x := tasksclient.DoneExercise{Name: e.Name, Sets: e.Sets, Partial: e.Partial, Note: e.Note}
			if e.Weight > 0 {
				x.Weight, x.Reps = e.Weight, e.Reps
			}
			for _, s := range e.BySet {
				x.BySet = append(x.BySet, tasksclient.Set(s))
			}
			done.Exercises = append(done.Exercises, x)
		}
		groups = append(groups, done)
	}
	if !f.Skipped() {
		for _, g := range f.Missed() {
			groups = append(groups, tasksclient.DoneGroup{Name: g.Name, Skipped: true, PlannedSets: g.Planned, Exercises: []tasksclient.DoneExercise{}})
		}
	}
	data["groups"], data["status"] = groups, tasksclient.WorkoutConfirmed
	if f.Skipped() {
		data["status"] = tasksclient.WorkoutSkipped
	}
	data["title"] = workoutTitle(f, kept.Title, names)
	if kept.Type == "" {
		data["type"] = typeStrength
	}
	if f.ProgramDay != nil {
		data["program_id"], data["program_day"] = f.ProgramID, *f.ProgramDay
	}
	if f.StartedAt != nil {
		data["started_at"] = f.StartedAt
	}
	if f.EndedAt != nil {
		data["ended_at"] = f.EndedAt
	}
	_, err = a.Tasks.SaveRecord(ctx, tasksclient.RecordWorkout, f.Record, tasksclient.RecordInput{Date: f.Date, At: f.StartedAt, Data: data})
	return err
}

func workoutTitle(f *forms.Workout, kept string, names []string) string {
	switch {
	case f.Title != "":
		return f.Title
	case kept != "":
		return kept
	case len(names) > 0:
		title := strings.Join(names, ", ")
		return strings.ToUpper(string([]rune(title)[:1])) + string([]rune(title)[1:])
	}
	return "Тренировка"
}

func (a *App) reportedWorkout(ctx context.Context, p models.ChatProfile, in models.WorkoutReport) (*forms.Workout, error) {
	loc, now := a.location(p), time.Now().UTC()
	at := now
	if in.StartedAt != nil {
		at = *in.StartedAt
	}
	date := in.Date
	if date == "" {
		date = a.dayAt(ctx, p.ChatID, loc, at, now).Date
	}
	if date > logic.LocalDate(now, loc) {
		return nil, fmt.Errorf("%w: тренировка %s ещё не наступила", models.ErrInvalid, date)
	}
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, date, date)
	if err != nil {
		return nil, err
	}
	id, w, err := sameWorkout(records, in)
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = uuid.NewString()
	}
	if len(in.Groups) > 0 || in.AsPlanned || in.NotDone {
		w.Groups = nil
	}
	if in.StartedAt != nil {
		w.StartedAt = in.StartedAt
	}
	if in.EndedAt != nil {
		w.EndedAt = in.EndedAt
	}
	f, err := a.workoutForm(ctx, loc, date, id, w, in.Groups)
	if err != nil {
		return nil, err
	}
	f.StartedAt, f.EndedAt = in.StartedAt, in.EndedAt
	switch {
	case in.NotDone:
		f.Skip()
	case in.AsPlanned:
		f.AllPlanned()
	}
	fillWorkout(f, in.Groups)
	if !in.NotDone && len(f.Picked) == 0 || in.Ask {
		f.Open()
		return f, nil
	}
	if !in.NotDone {
		f.Show()
	}
	return f, a.saveWorkout(ctx, f)
}

func sameWorkout(records []tasksclient.Record, in models.WorkoutReport) (string, tasksclient.Workout, error) {
	var best tasksclient.Record
	var found tasksclient.Workout
	gap := time.Duration(-1)
	for _, r := range records {
		w, err := decodeWorkout(r)
		if err != nil {
			return "", w, err
		}
		if in.Record != "" && strings.HasPrefix(r.ID, strings.ToLower(in.Record)) {
			return r.ID, w, nil
		}
		far := time.Duration(0)
		if in.StartedAt != nil && w.StartedAt != nil {
			far = in.StartedAt.Sub(*w.StartedAt).Abs()
			if far > 3*time.Hour {
				continue
			}
		}
		if gap < 0 || far < gap {
			best, found, gap = r, w, far
		}
	}
	if in.Record != "" {
		return "", found, fmt.Errorf("%w: тренировки %s в этот день нет", models.ErrInvalid, in.Record)
	}
	return best.ID, found, nil
}
