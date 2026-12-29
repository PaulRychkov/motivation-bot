package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const setsMost = 30

type setArgs struct {
	Weight float64 `json:"weight"`
	Reps   int     `json:"reps"`
	Times  int     `json:"times"`
	Kind   string  `json:"kind"`
}

type exerciseArgs struct {
	Name      string    `json:"name"`
	Sets      int       `json:"sets"`
	Done      []setArgs `json:"done"`
	Partial   bool      `json:"partial"`
	Note      string    `json:"note"`
	Weight    float64   `json:"weight"`
	AddWeight float64   `json:"add_weight"`
}

type groupArgs struct {
	Name      string         `json:"name"`
	Sets      int            `json:"sets"`
	Exercises []exerciseArgs `json:"exercises"`
	Partial   bool           `json:"partial"`
	Note      string         `json:"note"`
	AsLast    bool           `json:"as_last"`
	ByPlan    bool           `json:"by_plan"`
}

type workoutArgs struct {
	Workout string      `json:"workout"`
	Date    string      `json:"date"`
	From    string      `json:"day_from"`
	Started string      `json:"started"`
	Ended   string      `json:"ended"`
	Title   string      `json:"title"`
	NotDone bool        `json:"not_done"`
	Whole   bool        `json:"whole"`
	Groups  []groupArgs `json:"groups"`
	Remove  []string    `json:"remove"`
	Note    *string     `json:"note"`
}

func NewWorkoutTools(s Scope) *Static {
	to := NewStatic()
	s.addSaveWorkout(to)
	s.addMoveWorkout(to)
	s.addWorkoutForm(to)
	return to
}

func (s Scope) addSaveWorkout(to *Static) {
	set := obj(map[string]any{
		"weight": prop("number", "кг; не назвал — не передавай"), "reps": prop("integer", "повторов; не назвал («20 на разогрев») — не передавай"),
		"times": prop("integer", "сколько таких подходов подряд; один — не передавай"),
		"kind":  enumProp([]string{tasksclient.SetWarmup, tasksclient.SetWork, tasksclient.SetMax}, "warmup — разминочный, max — максимум дня, work — рабочий; не сказал — не передавай"),
	})
	exercise := obj(map[string]any{
		"name":       prop("string", "упражнение, как в программе или истории"),
		"done":       listOf(set, "подходы, которые он назвал, по порядку"),
		"sets":       prop("integer", "сколько всего подходов, если он назвал число"),
		"partial":    prop("boolean", "true, если подходов было больше, чем он назвал: сказал только максимум, «остальное не помню»"),
		"note":       prop("string", "его слова об этом упражнении, которые не ложатся в числа"),
		"weight":     prop("number", "только с as_last: новый вес вместо прошлого, подходы и повторы прежние"),
		"add_weight": prop("number", "только с as_last: на сколько кг больше прошлого, меньше — со знаком минус"),
	}, "name")
	group := obj(map[string]any{
		"name":      prop("string", "группа мышц, как в программе: «Грудь», «Бицепс», «Задние дельты»"),
		"exercises": listOf(exercise, "упражнения, если он их назвал"),
		"sets":      prop("integer", "подходов на эту группу всего — только число, которое он назвал именно для неё, не из другой группы"),
		"partial":   prop("boolean", "true, если он назвал не всё, что делал на эту группу"),
		"note":      prop("string", "его слова об этой группе"),
		"as_last":   prop("boolean", "он сказал «как в прошлый раз»: упражнения, подходы и веса возьмёт код из прошлой записи этой группы; в exercises — только то, что было иначе"),
		"by_plan":   prop("boolean", "он сказал, что сделал эту группу по плану: число подходов возьмёт код из программы"),
	}, "name")
	to.Add("save_workout",
		"Записать, что Павел сделал на тренировке, или поправить записанное. Передавай ровно то, что он сказал: неназванные группы, подходы и веса не додумывай и из программы не подставляй: число, которого нет ни в его словах, ни в записи этой группы за этот день, код не примет. «Как в прошлый раз», «то же самое», «те же веса» — as_last у группы: прошлую тренировку прочитает код и вернёт, из какой записи и что взял; числа из переписки за прошлый раз не выдавай. Если за этот день уже есть запись, вызов дополняет и поправляет её: что назвал — меняется, остальное остаётся; лишнее убирай через remove. Название и время записи сохранятся: время добавленного попадёт к самой группе, а время всей тренировки меняет вызов без groups. Вернёт, как стало и как было.",
		obj(map[string]any{
			"date":     prop("string", "день тренировки: YYYY-MM-DD, «сегодня», «вчера», «позавчера»"),
			"day_from": prop("string", dayFromAbout),
			"groups":   listOf(group, "что сделал"),
			"remove":   listOf(prop("string", ""), "группы или упражнения, которые из записи надо убрать"),
			"whole":    prop("boolean", "true — прежние группы записи неверны, оставить только названные сейчас"),
			"title":    prop("string", "название, если он его дал"),
			"started":  prop("string", "начало HH:MM, если назвал"),
			"ended":    prop("string", "конец HH:MM, если назвал"),
			"not_done": prop("boolean",
				"тренировки в этот день не было"),
			"note":    prop("string", "его слова обо всей тренировке: самочувствие, чего не помнит"),
			"workout": prop("string", "номер записи, если за день их несколько"),
		}, "date"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in workoutArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return s.saveWorkout(ctx, in)
		})
}

func (e exerciseArgs) told() (tasksclient.DoneExercise, error) {
	out := tasksclient.DoneExercise{Name: strings.TrimSpace(e.Name), Sets: e.Sets, Partial: e.Partial, Note: strings.TrimSpace(e.Note)}
	if out.Name == "" {
		return out, errors.New("у каждого упражнения нужен name")
	}
	for _, d := range e.Done {
		if d.Weight < 0 || d.Reps < 0 || d.Times < 0 {
			return out, fmt.Errorf("%s: числа не бывают отрицательными", out.Name)
		}
		for range max(1, d.Times) {
			out.BySet = append(out.BySet, tasksclient.Set{Weight: d.Weight, Reps: d.Reps, Kind: d.Kind})
		}
	}
	if len(out.BySet) > setsMost {
		return out, fmt.Errorf("%s: %d подходов не бывает", out.Name, len(out.BySet))
	}
	if out.Sets == 0 && !out.Partial {
		out.Sets = len(out.BySet)
	}
	if out.Sets > 0 && out.Sets < len(out.BySet) {
		return out, fmt.Errorf("%s: sets %d, а в done подходов %d", out.Name, out.Sets, len(out.BySet))
	}
	if out.Sets > len(out.BySet) && len(out.BySet) > 0 {
		out.Partial = true
	}
	return out, nil
}

func (g groupArgs) told() (tasksclient.DoneGroup, error) {
	out := tasksclient.DoneGroup{Name: strings.TrimSpace(g.Name), Sets: g.Sets, Partial: g.Partial, Note: strings.TrimSpace(g.Note), Exercises: []tasksclient.DoneExercise{}}
	if out.Name == "" {
		return out, errors.New("у каждой группы нужен name")
	}
	sum, all := 0, true
	for _, e := range g.Exercises {
		if !g.AsLast && (e.Weight != 0 || e.AddWeight != 0) {
			return out, fmt.Errorf("%s: weight и add_weight — только с as_last, иначе подходы передай в done", e.Name)
		}
		if e.Weight < 0 {
			return out, fmt.Errorf("%s: числа не бывают отрицательными", e.Name)
		}
		x, err := e.told()
		if err != nil {
			return out, err
		}
		sum, all = sum+x.Sets, all && x.Sets > 0
		out.Exercises = append(out.Exercises, x)
	}
	if out.Sets == 0 && all && !out.Partial {
		out.Sets = sum
	}
	if out.Sets > 0 && sum > out.Sets {
		return out, fmt.Errorf("%s: всего %d подходов, а по упражнениям выходит %d", out.Name, out.Sets, sum)
	}
	return out, nil
}

func (s Scope) saveWorkout(ctx context.Context, in workoutArgs) (string, error) {
	if !in.NotDone && len(in.Groups) == 0 && len(in.Remove) == 0 && in.Note == nil && in.Title == "" && in.Started == "" && in.Ended == "" {
		return "", errors.New("нечего записывать: нужны groups, remove, note, время или not_done")
	}
	told := models.WorkoutTold{Title: in.Title, NotDone: in.NotDone, Whole: in.Whole, Remove: in.Remove, Note: in.Note}
	for _, g := range in.Groups {
		done, err := g.told()
		if err != nil {
			return "", err
		}
		told.Groups = append(told.Groups, done)
		if g.ByPlan {
			told.ByPlan = append(told.ByPlan, done.Name)
		}
	}
	var err error
	if told.Date, err = s.day(in.Date); err != nil {
		return "", err
	}
	if err = s.talkedDay(told.Date, in.From); err != nil {
		return "", err
	}
	if told.StartedAt, err = s.moment(in.Date, in.Started); err != nil {
		return "", fmt.Errorf("started: %w", err)
	}
	if told.EndedAt, err = s.moment(in.Date, in.Ended); err != nil {
		return "", fmt.Errorf("ended: %w", err)
	}
	if told.StartedAt != nil && told.EndedAt != nil && told.EndedAt.Before(*told.StartedAt) {
		next := told.EndedAt.AddDate(0, 0, 1)
		told.EndedAt = &next
	}
	if in.Workout != "" {
		r, err := s.record(ctx, tasksclient.RecordWorkout, in.Workout)
		if err != nil {
			return "", err
		}
		told.Record = r.ID
	}
	if err = s.onlyHisFigures(ctx, told.Date, told.Record, in.Groups); err != nil {
		return "", err
	}
	copied, err := s.repeatLast(ctx, told.Date, in.Groups, told.Groups)
	if err != nil {
		return "", err
	}
	saved, err := s.Core.SaveWorkout(ctx, s.ChatID, told)
	if err != nil {
		return "", err
	}
	standing, next := s.sportStanding(ctx)
	return copied + circleLead(saved, next) + savedWorkoutText(saved, told) + standing, nil
}

func (s Scope) sportStanding(ctx context.Context) (string, string) {
	if s.Tasks == "" {
		return "", ""
	}
	return NewWellness(s.Tasks, s.Now, s.today).WithBand(s.Core, s.ChatID).standing(ctx)
}

func doneNames(state *models.WorkoutState) []string {
	var out []string
	if state == nil || state.Data.Status == tasksclient.WorkoutSkipped {
		return out
	}
	for _, g := range state.Data.Groups {
		if !g.Skipped {
			out = append(out, g.Name)
		}
	}
	return out
}

func without(names, gone []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return slices.ContainsFunc(gone, func(other string) bool { return tasksclient.SameName(name, other) })
	})
}

func circleLead(saved models.WorkoutSaved, next string) string {
	before, after := doneNames(saved.Before), doneNames(&saved.After)
	gone, came := without(before, after), without(after, before)
	if next == "" || len(gone)+len(came) == 0 {
		return ""
	}
	lead := "Дальше по кругу: следующая тренировка — " + next
	if len(gone) == 0 || len(came) == 0 {
		return lead + ".\n"
	}
	return "Замена: вместо «" + strings.Join(gone, "», «") + "» записано «" + strings.Join(came, "», «") + "». " + lead + " — назови это в ответе.\n"
}

func setsOrigin(after models.WorkoutState, told models.WorkoutTold) string {
	var planned, unplanned []string
	var borrowed strings.Builder
	for _, g := range told.Groups {
		at := slices.IndexFunc(after.Data.Groups, func(k tasksclient.DoneGroup) bool { return tasksclient.SameName(k.Name, g.Name) })
		if at < 0 {
			continue
		}
		saved, byPlan := after.Data.Groups[at], slices.ContainsFunc(told.ByPlan, func(name string) bool { return tasksclient.SameName(name, g.Name) })
		switch {
		case byPlan && saved.Sets == 0:
			unplanned = append(unplanned, saved.Name)
		case byPlan && g.Sets == 0 && saved.Sets == saved.PlannedSets:
			planned = append(planned, saved.Name+" "+strconv.Itoa(saved.Sets))
		case g.Sets > 0 && saved.Sets == 0:
			fmt.Fprintf(&borrowed, "«%s»: число подходов %d не записано — столько было у убранной группы, а чужое число группе не переносится. Если он назвал его именно для «%s», передай отдельным вызовом.\n", saved.Name, g.Sets, saved.Name)
		}
	}
	out := borrowed.String()
	if len(planned) > 0 {
		out += "Подходы взяты из программы, сам он числа не называл: " + strings.Join(planned, ", ") + ".\n"
	}
	if len(unplanned) > 0 {
		out += "В дне программы нет числа подходов для: " + strings.Join(unplanned, ", ") + " — оно осталось пустым.\n"
	}
	return out
}

func keptGroups(saved models.WorkoutSaved, told []tasksclient.DoneGroup) string {
	if saved.Before == nil || len(told) == 0 {
		return ""
	}
	named := map[string]bool{}
	for _, g := range told {
		named[strings.ToLower(g.Name)] = true
	}
	had := map[string]bool{}
	for _, g := range saved.Before.Data.Groups {
		had[strings.ToLower(g.Name)] = true
	}
	var kept []string
	for _, g := range saved.After.Data.Groups {
		if key := strings.ToLower(g.Name); had[key] && !named[key] && !g.Skipped {
			kept = append(kept, g.Name)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return "Из прежней записи остались группы, которых ты сейчас не передал: " + strings.Join(kept, ", ") + ". Так и должно быть, если он дополнил или уточнил часть. Убирай их через remove, только если он сам сказал, что их в этот день не было.\n"
}

func savedWorkoutText(saved models.WorkoutSaved, told models.WorkoutTold) string {
	var b strings.Builder
	now := WorkoutText(saved.After)
	if saved.Before != nil && WorkoutText(*saved.Before) == now {
		return "Запись уже была такой, ничего не изменилось: " + now + setsOrigin(saved.After, told)
	}
	b.WriteString("Записано: " + now)
	if saved.Before != nil && len(saved.Before.Data.Groups) > 0 {
		b.WriteString("До этого: " + WorkoutText(*saved.Before))
	}
	b.WriteString(keptGroups(saved, told.Groups))
	b.WriteString(setsOrigin(saved.After, told))
	if saved.Program != "" {
		b.WriteString("По программе это «" + saved.Program + "»")
		if len(saved.Untold) > 0 {
			b.WriteString(". Он не говорил о группах: " + strings.Join(saved.Untold, ", ") + "; в запись они не попали")
		}
		b.WriteString(".\n")
	}
	b.WriteString("Карточки у этой записи нет: Павел узнает о ней только из твоего ответа.")
	return b.String()
}

func WorkoutText(w models.WorkoutState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "тренировка %s за %s «%s»", shortID(w.Record), dayWords(w.Date), w.Data.Title)
	if w.Data.Status == tasksclient.WorkoutSkipped {
		return b.String() + ": не было.\n"
	}
	b.WriteString("\n")
	for _, g := range w.Data.Groups {
		b.WriteString("- " + groupText(g) + "\n")
	}
	if len(w.Data.Groups) == 0 {
		b.WriteString("- что делал, не записано\n")
	}
	if w.Data.Note != "" {
		b.WriteString("- его слова: " + w.Data.Note + "\n")
	}
	return b.String()
}

func setsWord(n int) string {
	return texts.Count(n, "подход", "подхода", "подходов")
}

func groupText(g tasksclient.DoneGroup) string {
	var parts []string
	if g.Skipped {
		parts = append(parts, "пропустил")
	}
	if g.Sets > 0 {
		parts = append(parts, "всего "+setsWord(g.Sets))
	}
	for _, e := range g.Exercises {
		parts = append(parts, exerciseText(e))
	}
	if g.Partial {
		parts = append(parts, "назвал не всё")
	}
	if g.Note != "" {
		parts = append(parts, "его слова: "+g.Note)
	}
	if len(parts) == 0 {
		return g.Name + ": делал, подробностей не назвал"
	}
	return g.Name + ": " + strings.Join(parts, "; ")
}

var setKindWords = map[string]string{tasksclient.SetWarmup: " разминка", tasksclient.SetMax: " максимум"}

func setText(s tasksclient.Set) string {
	text := figure(s.Weight) + " кг"
	if s.Weight == 0 {
		text = "без веса"
	}
	if s.Reps > 0 {
		text += fmt.Sprintf(" × %d", s.Reps)
	}
	return text + setKindWords[s.Kind]
}

func setRuns(sets []tasksclient.Set) []string {
	var out []string
	for i := 0; i < len(sets); {
		same := i
		for same < len(sets) && sets[same] == sets[i] {
			same++
		}
		text := setText(sets[i])
		if same-i > 1 {
			text = texts.Count(same-i, "раз", "раза", "раз") + " по " + text
		}
		out, i = append(out, text), same
	}
	return out
}

func exerciseText(e tasksclient.DoneExercise) string {
	var parts []string
	if e.Sets > 0 {
		parts = append(parts, setsWord(e.Sets))
	}
	parts = append(parts, setRuns(e.BySet)...)
	if len(e.BySet) == 0 && (e.Weight > 0 || e.Reps > 0) {
		parts = append(parts, setText(tasksclient.Set{Weight: e.Weight, Reps: e.Reps}))
	}
	if e.Partial {
		parts = append(parts, "остальные подходы не назвал")
	}
	if e.Note != "" {
		parts = append(parts, "его слова: "+e.Note)
	}
	if len(parts) == 0 {
		return e.Name
	}
	return e.Name + " — " + strings.Join(parts, ", ")
}

func (s Scope) addMoveWorkout(to *Static) {
	to.Add("move_workout",
		"Перенести записанное содержание тренировки на другой день, когда Павел говорит, что она была не в тот день. Время и пульс с браслета остаются на своём дне.",
		obj(map[string]any{
			"from":    prop("string", "день, где она записана: YYYY-MM-DD"),
			"to":      prop("string", "день, когда она была на самом деле: YYYY-MM-DD"),
			"workout": prop("string", "номер записи, если за день их несколько"),
		}, "from", "to"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				From    string `json:"from"`
				To      string `json:"to"`
				Workout string `json:"workout"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			var move models.WorkoutMove
			var err error
			if move.From, err = s.day(in.From); err != nil {
				return "", err
			}
			if move.To, err = s.day(in.To); err != nil {
				return "", err
			}
			if in.Workout != "" {
				r, err := s.record(ctx, tasksclient.RecordWorkout, in.Workout)
				if err != nil {
					return "", err
				}
				move.Record = r.ID
			}
			moved, err := s.Core.MoveWorkout(ctx, s.ChatID, move)
			if err != nil {
				return "", err
			}
			out := "Перенесено: " + WorkoutText(moved.After)
			if moved.Left != nil {
				out += "На прежнем дне осталось измеренное браслетом: " + WorkoutText(*moved.Left)
			}
			standing, _ := s.sportStanding(ctx)
			return out + standing, nil
		})
}

func (s Scope) addWorkoutForm(to *Static) {
	to.Add("show_workout_form",
		"Показать форму с кнопками, где Павел сам отметит группы, подходы и веса. Только когда он сам просит форму или кнопки. Сказал словами — save_workout.",
		obj(map[string]any{"date": prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»; пусто — сегодня")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in workoutArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			day, err := s.day(in.Date)
			if err != nil {
				return "", err
			}
			card, err := s.open(ctx, models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{Date: day, Ask: true}})
			if err != nil {
				return "", err
			}
			return "Форма показана Павлу:\n" + card.Text, nil
		})
}
