package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const plainWorkout = "Тренировка"

type storedWorkout struct {
	id    string
	date  string
	known bool
	raw   map[string]any
	data  tasksclient.Workout
}

func (s storedWorkout) state() models.WorkoutState {
	return models.WorkoutState{Record: s.id, Date: s.date, Data: s.data}
}

func (s storedWorkout) before() *models.WorkoutState {
	if !s.known {
		return nil
	}
	state := s.state()
	return &state
}

func (s storedWorkout) measured() bool { return s.data.StartedAt != nil && s.data.Source != "" }

func sameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func properName(name string, known []string) string {
	name = strings.TrimSpace(name)
	if at := slices.IndexFunc(known, func(k string) bool { return sameName(k, name) }); at >= 0 {
		return strings.TrimSpace(known[at])
	}
	if r := []rune(name); len(r) > 0 {
		return strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return name
}

func programOf(summary tasksclient.SportSummary) tasksclient.Program {
	var program tasksclient.Program
	if summary.Program == nil || json.Unmarshal(summary.Program.Data, &program) != nil {
		return tasksclient.Program{}
	}
	return program
}

func (a *App) properNames(ctx context.Context, summary tasksclient.SportSummary, told []tasksclient.DoneGroup) []tasksclient.DoneGroup {
	var groups, exercises []string
	for _, day := range programOf(summary).Days {
		for _, g := range day.Groups {
			groups = append(groups, g.Name)
			for _, e := range g.Exercises {
				exercises = append(exercises, e.Name)
			}
		}
	}
	known, err := a.Tasks.Exercises(ctx)
	if err != nil {
		a.Log.Warn("прежние упражнения", zap.Error(err))
	}
	for _, g := range known {
		groups = append(groups, g.Group)
		for _, e := range g.Exercises {
			exercises = append(exercises, e.Name)
		}
	}
	out := slices.Clone(told)
	for i, g := range out {
		out[i].Name = properName(g.Name, groups)
		out[i].Exercises = slices.Clone(g.Exercises)
		for j, e := range g.Exercises {
			out[i].Exercises[j].Name = properName(e.Name, exercises)
		}
	}
	return out
}

func listed(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return sameName(n, name) })
}

func groupAt(groups []tasksclient.DoneGroup, name string) int {
	return slices.IndexFunc(groups, func(g tasksclient.DoneGroup) bool { return sameName(g.Name, name) })
}

func toldGroups(kept []tasksclient.DoneGroup, in models.WorkoutTold) []tasksclient.DoneGroup {
	var groups []tasksclient.DoneGroup
	for _, g := range kept {
		if !in.Whole || groupAt(in.Groups, g.Name) >= 0 {
			groups = append(groups, g.Without(in.Remove))
		}
	}
	for _, g := range in.Groups {
		if at := groupAt(groups, g.Name); at >= 0 {
			groups[at] = groups[at].Overlaid(g)
		} else {
			groups = append(groups, g)
		}
	}
	return slices.DeleteFunc(groups, func(g tasksclient.DoneGroup) bool { return listed(in.Remove, g.Name) })
}

func ownSets(kept []tasksclient.DoneGroup, in models.WorkoutTold) []tasksclient.DoneGroup {
	var leaving []int
	for _, g := range kept {
		if g.Sets > 0 && (listed(in.Remove, g.Name) || in.Whole && groupAt(in.Groups, g.Name) < 0) {
			leaving = append(leaving, g.Sets)
		}
	}
	out := slices.Clone(in.Groups)
	for i, g := range out {
		if len(g.Exercises) == 0 && groupAt(kept, g.Name) < 0 && slices.Contains(leaving, g.Sets) {
			out[i].Sets = 0
		}
	}
	return out
}

func shortened(kept []tasksclient.DoneGroup, in models.WorkoutTold) error {
	for _, g := range in.Groups {
		at := groupAt(kept, g.Name)
		if at < 0 || listed(in.Remove, g.Name) {
			continue
		}
		for _, e := range g.Exercises {
			was := kept[at].Exercise(e.Name)
			if was < 0 || listed(in.Remove, e.Name) || !e.Partial || e.Sets > 0 || len(e.BySet) == 0 {
				continue
			}
			if old := kept[at].Exercises[was]; len(e.BySet) < old.Count() {
				return fmt.Errorf("%w: у «%s» уже записано подходов: %d%s, а сейчас названа только часть, и остальные пропали бы. Передай в done все подходы вместе с его изменениями, без partial", models.ErrInvalid, old.Name, old.Count(), setsList(old))
			}
		}
	}
	return nil
}

func setsList(e tasksclient.DoneExercise) string {
	var out []string
	for _, s := range e.BySet {
		if s.Weight > 0 {
			out = append(out, forms.Figures(s.Weight, s.Reps))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return " (" + strings.Join(out, ", ") + ")"
}

func takePlanned(groups []tasksclient.DoneGroup, named []string) {
	for i, g := range groups {
		if g.Sets == 0 && g.PlannedSets > 0 && listed(named, g.Name) {
			groups[i].Sets, groups[i].Partial = g.PlannedSets, false
		}
	}
}

func numbered(groups []tasksclient.DoneGroup) []tasksclient.DoneGroup {
	out := append([]tasksclient.DoneGroup{}, groups...)
	for i := range out {
		out[i].Order = i + 1
		if out[i].Exercises == nil {
			out[i].Exercises = []tasksclient.DoneExercise{}
		}
	}
	return out
}

func (a *App) storedWorkout(ctx context.Context, date string, in models.WorkoutTold) (storedWorkout, error) {
	records, err := a.Tasks.Records(ctx, tasksclient.RecordWorkout, date, date)
	if err != nil {
		return storedWorkout{}, err
	}
	records = slices.DeleteFunc(records, func(r tasksclient.Record) bool { return r.Date != date })
	id, data, err := sameWorkout(records, models.WorkoutReport{Record: in.Record, StartedAt: in.StartedAt})
	if err != nil {
		return storedWorkout{}, err
	}
	out := storedWorkout{id: id, date: date, known: id != "", raw: map[string]any{}, data: data}
	if !out.known {
		out.id = uuid.NewString()
		return out, nil
	}
	for _, r := range records {
		if r.ID == id {
			if err := json.Unmarshal(r.Data, &out.raw); err != nil {
				return out, fmt.Errorf("тренировка %s: %w", id, err)
			}
		}
	}
	return out, nil
}

func (a *App) writeWorkout(ctx context.Context, kept storedWorkout, change map[string]any, at *time.Time) (storedWorkout, error) {
	data := maps.Clone(kept.raw)
	maps.Copy(data, change)
	saved, err := a.Tasks.SaveRecord(ctx, tasksclient.RecordWorkout, kept.id, tasksclient.RecordInput{Date: kept.date, At: at, Data: data})
	if err != nil {
		return kept, invalidFrom(err)
	}
	out := storedWorkout{id: saved.ID, date: saved.Date, known: true, raw: map[string]any{}}
	if err := json.Unmarshal(saved.Data, &out.raw); err != nil {
		return out, fmt.Errorf("тренировка %s: %w", saved.ID, err)
	}
	out.data, err = decodeWorkout(saved)
	return out, err
}

type workoutPlan struct {
	program string
	day     *int
	title   string
	groups  []tasksclient.PlannedGroup
}

func planOf(summary tasksclient.SportSummary, date string, kept tasksclient.Workout, groups []tasksclient.DoneGroup) workoutPlan {
	day, title, program, index := plannedDay(summary, date, kept, groups)
	if day == nil || dayFits([]tasksclient.ProgramDay{*day}, 0, groups) == 0 {
		return workoutPlan{}
	}
	return workoutPlan{program: program, day: index, title: title, groups: day.Groups}
}

func (p workoutPlan) replaces(kept tasksclient.Workout) bool {
	return kept.ProgramDay != nil && (p.day == nil || *p.day != *kept.ProgramDay || p.program != kept.ProgramID)
}

func (p workoutPlan) mark(groups []tasksclient.DoneGroup) {
	for i, g := range groups {
		groups[i].PlannedSets = 0
		for _, planned := range p.groups {
			if sameName(planned.Name, g.Name) {
				groups[i].PlannedSets = planned.Sets
			}
		}
	}
}

func (p workoutPlan) untold(groups []tasksclient.DoneGroup) []string {
	var out []string
	for _, planned := range p.groups {
		if !slices.ContainsFunc(groups, func(g tasksclient.DoneGroup) bool { return sameName(g.Name, planned.Name) }) {
			out = append(out, planned.Name)
		}
	}
	return out
}

func toldTitle(in models.WorkoutTold, plan workoutPlan, groups []tasksclient.DoneGroup) string {
	switch {
	case strings.TrimSpace(in.Title) != "":
		return strings.TrimSpace(in.Title)
	case plan.title != "":
		return plan.title
	case len(groups) == 0:
		return plainWorkout
	}
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = strings.ToLower(g.Name)
	}
	title := []rune(strings.Join(names, ", "))
	return strings.ToUpper(string(title[:1])) + string(title[1:])
}

func addsTo(kept tasksclient.Workout, in models.WorkoutTold) bool {
	named := slices.Clone(in.Remove)
	for _, g := range in.Groups {
		named = append(named, g.Name)
	}
	return !in.Whole && len(in.Groups) > 0 && slices.ContainsFunc(kept.Groups, func(done tasksclient.DoneGroup) bool {
		return !done.Skipped && !slices.ContainsFunc(named, func(name string) bool { return sameName(name, done.Name) })
	})
}

func toldHours(in models.WorkoutTold, loc *time.Location) string {
	clock := func(at *time.Time) string { return at.In(loc).Format("15:04") }
	switch {
	case in.StartedAt != nil && in.EndedAt != nil:
		return clock(in.StartedAt) + "–" + clock(in.EndedAt)
	case in.StartedAt != nil:
		return "с " + clock(in.StartedAt)
	case in.EndedAt != nil:
		return "до " + clock(in.EndedAt)
	}
	return ""
}

func partOf(in models.WorkoutTold, loc *time.Location) models.WorkoutTold {
	if hours := toldHours(in, loc); hours != "" {
		in.Groups = slices.Clone(in.Groups)
		for i, g := range in.Groups {
			in.Groups[i].Note = strings.TrimPrefix(strings.TrimSpace(g.Note)+", "+hours, ", ")
		}
	}
	in.Title, in.StartedAt, in.EndedAt = "", nil, nil
	return in
}

func (a *App) SaveWorkout(ctx context.Context, chatID int64, in models.WorkoutTold) (models.WorkoutSaved, error) {
	ctx, cancel := detached(ctx)
	defer cancel()
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	loc, now := a.location(p), time.Now().UTC()
	if in.Date == "" {
		at := now
		if in.StartedAt != nil {
			at = *in.StartedAt
		}
		in.Date = a.dayAt(ctx, chatID, loc, at, now).Date
	}
	if in.Date > logic.LocalDate(now, loc) {
		return models.WorkoutSaved{}, fmt.Errorf("%w: %s ещё не наступило", models.ErrInvalid, in.Date)
	}
	kept, err := a.storedWorkout(ctx, in.Date, in)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	summary, err := a.Tasks.SportSummary(ctx)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	in.Groups = a.properNames(ctx, summary, in.Groups)
	if addsTo(kept.data, in) {
		in = partOf(in, loc)
	}
	if err := shortened(kept.data.Groups, in); err != nil {
		return models.WorkoutSaved{}, err
	}
	in.Groups = ownSets(kept.data.Groups, in)
	groups := toldGroups(kept.data.Groups, in)
	kind := firstOf(in.Type, kept.data.Type, typeStrength)
	change := map[string]any{"status": tasksclient.WorkoutConfirmed, "type": kind}
	var plan workoutPlan
	if in.NotDone {
		groups = nil
		change["status"] = tasksclient.WorkoutSkipped
	} else if kind == typeStrength {
		plan = planOf(summary, in.Date, tasksclient.Workout{Type: kind, ProgramID: kept.data.ProgramID, ProgramDay: kept.data.ProgramDay}, groups)
	}
	plan.mark(groups)
	takePlanned(groups, in.ByPlan)
	if plan.replaces(kept.data) {
		groups = slices.DeleteFunc(groups, func(g tasksclient.DoneGroup) bool {
			return g.Skipped && g.PlannedSets == 0 && groupAt(in.Groups, g.Name) < 0
		})
	}
	groups = numbered(groups)
	change["groups"], change["title"] = groups, toldTitle(in, plan, groups)
	change["program_id"], change["program_day"] = plan.program, plan.day
	if in.StartedAt != nil {
		change["started_at"] = in.StartedAt
	}
	if in.EndedAt != nil {
		change["ended_at"] = in.EndedAt
	}
	if in.Note != nil {
		change["note"] = strings.TrimSpace(*in.Note)
	}
	saved, err := a.writeWorkout(ctx, kept, change, in.StartedAt)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	a.settleWorkoutForm(ctx, p, saved.id)
	a.record(ctx, chatID, models.ThreadBody, kindWorkoutSave, "Записана тренировка "+workoutWhen(saved.date, saved.data, loc), models.RunDone, saved.data.Title)
	if !in.NotDone {
		a.closeTrainedDate(ctx, p, loc, now, saved.date)
	}
	return models.WorkoutSaved{Before: kept.before(), After: saved.state(), Program: plan.title, Untold: plan.untold(groups)}, nil
}

func (a *App) MoveWorkout(ctx context.Context, chatID int64, in models.WorkoutMove) (models.WorkoutSaved, error) {
	ctx, cancel := detached(ctx)
	defer cancel()
	p, err := a.ProfileByChatID(ctx, chatID)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	loc := a.location(p)
	if in.To == "" || in.To > logic.LocalDate(time.Now(), loc) {
		return models.WorkoutSaved{}, fmt.Errorf("%w: перенести можно только на прошедший день или сегодня", models.ErrInvalid)
	}
	from, err := a.storedWorkout(ctx, in.From, models.WorkoutTold{Record: in.Record})
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	if !from.known || len(from.data.Groups) == 0 {
		return models.WorkoutSaved{}, fmt.Errorf("%w: за %s не записано, что делал", models.ErrInvalid, in.From)
	}
	to, err := a.storedWorkout(ctx, in.To, models.WorkoutTold{})
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	if from.id == to.id {
		return models.WorkoutSaved{}, fmt.Errorf("%w: тренировка уже стоит на %s", models.ErrInvalid, in.To)
	}
	if len(to.data.Groups) > 0 {
		return models.WorkoutSaved{}, fmt.Errorf("%w: за %s уже записано «%s»; сначала перенеси или удали эту запись", models.ErrInvalid, in.To, to.data.Title)
	}
	change := map[string]any{"status": tasksclient.WorkoutConfirmed}
	for _, key := range []string{"groups", "title", "type", "program_id", "program_day", "note"} {
		change[key] = from.raw[key]
	}
	saved, err := a.writeWorkout(ctx, to, change, to.data.StartedAt)
	if err != nil {
		return models.WorkoutSaved{}, err
	}
	out := models.WorkoutSaved{Before: from.before(), After: saved.state()}
	if from.measured() {
		left, err := a.writeWorkout(ctx, from, map[string]any{
			"status": tasksclient.WorkoutMeasured, "groups": []tasksclient.DoneGroup{}, "title": plainWorkout, "program_id": "", "program_day": nil, "note": "",
		}, from.data.StartedAt)
		if err != nil {
			return out, err
		}
		state := left.state()
		out.Left = &state
	} else if err := a.Tasks.DeleteRecord(ctx, tasksclient.RecordWorkout, from.id); err != nil {
		return out, err
	}
	a.settleWorkoutForm(ctx, p, from.id)
	a.settleWorkoutForm(ctx, p, saved.id)
	a.record(ctx, chatID, models.ThreadBody, kindWorkoutSave, "Тренировка перенесена на "+workoutWhen(saved.date, saved.data, loc), models.RunDone, saved.data.Title)
	return out, nil
}

func (a *App) settleWorkoutForm(ctx context.Context, p models.ChatProfile, record string) {
	row, known, err := a.formBySubject(ctx, p.ChatID, forms.KindWorkout, workoutSubject(record))
	if err != nil || !known || row.Status == models.FormCancelled {
		return
	}
	if err := a.DB.WithContext(ctx).Model(&models.Form{}).Where("id = ?", row.ID).
		Updates(map[string]any{"status": models.FormCancelled, "updated_at": time.Now().UTC()}).Error; err != nil {
		a.Log.Warn("закрытие формы тренировки", zap.Error(err))
		return
	}
	if row.DialogMessageID == nil {
		return
	}
	if _, err := a.DeleteMessage(ctx, p.ChatID, row.DialogMessageID.String()); err != nil {
		a.Log.Warn("сообщение формы тренировки", zap.Error(err))
	}
}
