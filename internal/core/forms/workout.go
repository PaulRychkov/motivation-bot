package forms

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	screenGroups   = "groups"
	screenMore     = "more"
	screenGroup    = "group"
	screenExercise = "exercise"
	screenDone     = "done"
	screenSkipped  = "skipped"

	exercisesShown = 6
	groupsShown    = 14
	mostSets       = 40
	defaultSets    = 3
	defaultReps    = 10
)

type Set struct {
	Weight float64 `json:"weight"`
	Reps   int     `json:"reps"`
	Kind   string  `json:"kind,omitempty"`
}

type Exercise struct {
	Name    string  `json:"name"`
	Picked  bool    `json:"picked,omitempty"`
	Touched bool    `json:"touched,omitempty"`
	Sets    int     `json:"sets,omitempty"`
	Weight  float64 `json:"weight,omitempty"`
	Reps    int     `json:"reps,omitempty"`
	BySet   []Set   `json:"by_set,omitempty"`
	Last    string  `json:"last,omitempty"`
	Partial bool    `json:"partial,omitempty"`
	Note    string  `json:"note,omitempty"`
}

type Group struct {
	Name      string     `json:"name"`
	Planned   int        `json:"planned,omitempty"`
	Sets      int        `json:"sets,omitempty"`
	Stated    int        `json:"stated,omitempty"`
	Exercises []Exercise `json:"exercises"`
	All       bool       `json:"all,omitempty"`
	Partial   bool       `json:"partial,omitempty"`
	Note      string     `json:"note,omitempty"`
}

type Workout struct {
	Record     string                `json:"record,omitempty"`
	Date       string                `json:"date"`
	When       string                `json:"when,omitempty"`
	Title      string                `json:"title"`
	ProgramID  string                `json:"program_id,omitempty"`
	ProgramDay *int                  `json:"program_day,omitempty"`
	NoWeights  bool                  `json:"no_weights,omitempty"`
	Groups     []Group               `json:"groups"`
	Others     []string              `json:"others,omitempty"`
	Picked     []string              `json:"picked"`
	Screen     string                `json:"screen"`
	Step       int                   `json:"step"`
	At         int                   `json:"at"`
	SetAt      int                   `json:"set_at"`
	StartedAt  *time.Time            `json:"started_at,omitempty"`
	EndedAt    *time.Time            `json:"ended_at,omitempty"`
	Catalog    map[string][]Exercise `json:"catalog,omitempty"`
}

func (w *Workout) Open() { w.Screen = screenGroups }

func (w *Workout) Skip() { w.Picked, w.Screen = nil, screenSkipped }

func (w *Workout) Has(name string) bool { return w.group(name) != nil }

func (w *Workout) AllPlanned() {
	w.Picked = nil
	for _, g := range w.Groups {
		if g.Planned > 0 {
			w.toggle(g.Name)
		}
	}
}

func (w *Workout) Omit(name string) {
	if g := w.group(name); g != nil && slices.Contains(w.Picked, g.Name) {
		w.toggle(g.Name)
	}
}

func (w *Workout) Fill(done Group) {
	g := w.group(done.Name)
	if g == nil {
		g = w.addOther(done.Name)
	}
	if !slices.Contains(w.Picked, g.Name) {
		w.Picked = append(w.Picked, g.Name)
	}
	g.Sets, g.Stated, g.Partial, g.Note = done.Sets, done.Sets, done.Partial, done.Note
	for _, e := range done.Exercises {
		at := slices.IndexFunc(g.Exercises, func(x Exercise) bool { return strings.EqualFold(x.Name, e.Name) })
		if at < 0 {
			g.Exercises = slices.Insert(g.Exercises, 0, Exercise{Name: e.Name})
			at = 0
		}
		name, last := g.Exercises[at].Name, g.Exercises[at].Last
		g.Exercises[at] = e
		g.Exercises[at].Name = name
		x := &g.Exercises[at]
		x.Picked, x.Touched, x.Last, x.Sets = true, true, last, max(e.Sets, len(e.BySet))
	}
}

func (w *Workout) addOther(name string) *Group {
	exercises := w.Catalog[name]
	if at := slices.IndexFunc(w.Others, func(o string) bool { return strings.EqualFold(o, name) }); at >= 0 {
		name = w.Others[at]
		exercises = w.Catalog[name]
		w.Others = slices.Delete(w.Others, at, at+1)
	}
	w.Groups = append(w.Groups, Group{Name: name, Exercises: exercises})
	return &w.Groups[len(w.Groups)-1]
}

func (w *Workout) Show() { w.Screen = screenDone }

func (w *Workout) Saved() bool { return w.Screen == screenDone }

func (w *Workout) Skipped() bool { return w.Screen == screenSkipped }

func (w *Workout) group(name string) *Group {
	for i := range w.Groups {
		if strings.EqualFold(w.Groups[i].Name, name) {
			return &w.Groups[i]
		}
	}
	return nil
}

func (w *Workout) Done() []Group {
	out := make([]Group, 0, len(w.Picked))
	for _, name := range w.Picked {
		if g := w.group(name); g != nil {
			out = append(out, *g)
		}
	}
	return out
}

func (w *Workout) Missed() []Group {
	var out []Group
	for _, g := range w.Groups {
		if g.Planned > 0 && !slices.Contains(w.Picked, g.Name) {
			out = append(out, g)
		}
	}
	return out
}

func (g Group) DoneExercises() []Exercise {
	var out []Exercise
	for _, e := range g.Exercises {
		if e.Picked {
			out = append(out, e)
		}
	}
	return out
}

func (g Group) Total() int {
	total := 0
	for _, e := range g.Exercises {
		if e.Picked {
			total += e.Sets
		}
	}
	if total > 0 {
		return max(total, g.Stated)
	}
	return g.Sets
}

func (w *Workout) toggle(name string) {
	if at := slices.Index(w.Picked, name); at >= 0 {
		w.Picked = slices.Delete(w.Picked, at, at+1)
		return
	}
	w.Picked = append(w.Picked, name)
	if g := w.group(name); g != nil && g.Sets == 0 {
		g.Sets = g.Planned
		if g.Sets == 0 {
			g.Sets = defaultSets
		}
	}
}

func (w *Workout) current() *Group {
	if w.Step < 0 || w.Step >= len(w.Picked) {
		return nil
	}
	return w.group(w.Picked[w.Step])
}

func (g *Group) spread() {
	if g.Planned == 0 {
		return
	}
	left, free := g.Planned, 0
	for _, e := range g.Exercises {
		if e.Picked && e.Touched {
			left -= e.Sets
		} else if e.Picked {
			free++
		}
	}
	for i := range g.Exercises {
		e := &g.Exercises[i]
		if !e.Picked || e.Touched {
			continue
		}
		e.Sets = max(1, (left+free-1)/free)
		left -= e.Sets
		free--
	}
}

func (g *Group) pick(i int) {
	e := &g.Exercises[i]
	e.Picked = true
	if e.Sets == 0 {
		e.Sets = defaultSets
	}
	if e.Reps == 0 {
		e.Reps = defaultReps
	}
	g.spread()
}

func (e *Exercise) changeSets(delta int) {
	e.Touched = true
	e.Sets = min(mostSets, e.Sets+delta)
	if e.Sets <= 0 {
		e.Picked, e.Touched, e.Sets, e.BySet = false, false, 0, nil
		return
	}
	if len(e.BySet) > 0 {
		for len(e.BySet) < e.Sets {
			e.BySet = append(e.BySet, e.BySet[len(e.BySet)-1])
		}
		e.BySet = e.BySet[:e.Sets]
	}
}

func (w *Workout) Press(act string) (Event, error) {
	switch act {
	case "edit":
		w.Screen = screenGroups
		return EventNone, nil
	case "skip":
		w.Skip()
		return EventSave, nil
	}
	switch w.Screen {
	case screenGroups:
		return w.pressGroups(act)
	case screenMore:
		return w.pressMore(act)
	case screenGroup:
		return w.pressGroup(act)
	case screenExercise:
		return w.pressExercise(act)
	}
	return EventNone, ErrUnknownAct
}

func (w *Workout) pressGroups(act string) (Event, error) {
	switch act {
	case "all":
		w.AllPlanned()
		return EventNone, nil
	case "more":
		w.Screen = screenMore
		return EventNone, nil
	case "next":
		if len(w.Picked) == 0 {
			return EventNone, nil
		}
		w.Step, w.Screen = 0, screenGroup
		return EventNone, nil
	}
	i, ok := indexed(act, "g", len(w.Groups))
	if !ok {
		return EventNone, ErrUnknownAct
	}
	w.toggle(w.Groups[i].Name)
	return EventNone, nil
}

func (w *Workout) pressMore(act string) (Event, error) {
	if act == "back" {
		w.Screen = screenGroups
		return EventNone, nil
	}
	i, ok := indexed(act, "a", len(w.Others))
	if !ok {
		return EventNone, ErrUnknownAct
	}
	w.toggle(w.addOther(w.Others[i]).Name)
	w.Screen = screenGroups
	return EventNone, nil
}

func (w *Workout) pressGroup(act string) (Event, error) {
	g := w.current()
	if g == nil {
		w.Screen = screenGroups
		return EventNone, nil
	}
	switch act {
	case "back":
		if w.Step == 0 {
			w.Screen = screenGroups
		} else {
			w.Step--
		}
		return EventNone, nil
	case "next":
		if w.Step+1 < len(w.Picked) {
			w.Step++
			return EventNone, nil
		}
		w.Screen = screenDone
		return EventSave, nil
	case "page":
		g.All = !g.All
		return EventNone, nil
	case "s+", "s-":
		if act == "s+" {
			g.Sets = min(mostSets, g.Sets+1)
		} else {
			g.Sets = max(1, g.Sets-1)
		}
		return EventNone, nil
	}
	for _, kind := range []string{"p", "m", "e"} {
		i, ok := indexed(act, kind, len(g.Exercises))
		if !ok {
			continue
		}
		e := &g.Exercises[i]
		switch {
		case kind == "p" && e.Picked:
			e.changeSets(1)
		case kind == "m" && e.Picked:
			g.Stated = max(0, g.Stated-1)
			e.changeSets(-1)
			g.spread()
		case kind == "e" && !e.Picked:
			g.pick(i)
		case kind == "e" && !w.NoWeights:
			w.At, w.SetAt, w.Screen = i, 0, screenExercise
		default:
			return EventNone, ErrUnknownAct
		}
		return EventNone, nil
	}
	return EventNone, ErrUnknownAct
}

func (w *Workout) pressExercise(act string) (Event, error) {
	g := w.current()
	if g == nil || w.At >= len(g.Exercises) {
		w.Screen = screenGroups
		return EventNone, nil
	}
	e := &g.Exercises[w.At]
	switch act {
	case "ok":
		w.Screen = screenGroup
		return EventNone, nil
	case "by":
		if len(e.BySet) > 0 {
			e.Weight, e.Reps, e.BySet = e.BySet[0].Weight, e.BySet[0].Reps, nil
			return EventNone, nil
		}
		for range e.Sets {
			e.BySet = append(e.BySet, Set{Weight: e.Weight, Reps: e.Reps})
		}
		w.SetAt = 0
		return EventNone, nil
	case "s+":
		e.changeSets(1)
		return EventNone, nil
	case "s-":
		if e.Sets > 1 {
			g.Stated = max(0, g.Stated-1)
			e.changeSets(-1)
			w.SetAt = min(w.SetAt, e.Sets-1)
		}
		return EventNone, nil
	}
	if i, ok := indexed(act, "n", len(e.BySet)); ok {
		w.SetAt = i
		return EventNone, nil
	}
	if raw, ok := strings.CutPrefix(act, "w"); ok {
		delta, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return EventNone, ErrUnknownAct
		}
		for i := range e.BySet {
			if i >= w.SetAt {
				e.BySet[i].Weight = max(0, e.BySet[i].Weight+delta)
			}
		}
		if len(e.BySet) == 0 {
			e.Weight = max(0, e.Weight+delta)
		}
		return EventNone, nil
	}
	if raw, ok := strings.CutPrefix(act, "r"); ok {
		delta, err := strconv.Atoi(raw)
		if err != nil {
			return EventNone, ErrUnknownAct
		}
		if len(e.BySet) > 0 {
			e.BySet[w.SetAt].Reps = max(1, e.BySet[w.SetAt].Reps+delta)
		} else {
			e.Reps = max(1, e.Reps+delta)
		}
		return EventNone, nil
	}
	return EventNone, ErrUnknownAct
}

func (w *Workout) heading() string {
	if w.When != "" {
		return "Тренировка " + w.When
	}
	return "Тренировка"
}

func (w *Workout) View() View {
	v := View{Kind: KindWorkout, Title: w.heading()}
	switch w.Screen {
	case screenMore:
		w.viewMore(&v)
	case screenGroup:
		w.viewGroup(&v)
	case screenExercise:
		w.viewExercise(&v)
	case screenDone:
		w.viewDone(&v)
	case screenSkipped:
		v.Text = "Отмечено: тренировки не было."
		v.Rows = [][]Button{{{Text: "Исправить", Act: "edit"}}}
	default:
		w.viewGroups(&v)
	}
	return v
}

func (w *Workout) viewGroups(v *View) {
	v.Text = "Отметь группы в том порядке, в каком делал."
	if w.Title != "" {
		v.Text = "По программе: " + w.Title + ".\n" + v.Text
	}
	planned := false
	for i, g := range w.Groups {
		text := g.Name
		if g.Planned > 0 {
			text += " · " + strconv.Itoa(g.Planned)
			planned = true
		}
		at := slices.Index(w.Picked, g.Name)
		if at >= 0 {
			text = fmt.Sprintf("%d. %s", at+1, text)
		}
		v.Rows = append(v.Rows, []Button{{Text: text, Act: "g" + strconv.Itoa(i), On: check(at >= 0)}})
	}
	row := []Button{}
	if planned {
		row = append(row, Button{Text: "Всё по плану", Act: "all"})
	}
	if len(w.Others) > 0 {
		row = append(row, Button{Text: "Другая группа", Act: "more"})
	}
	if len(row) > 0 {
		v.Rows = append(v.Rows, row)
	}
	last := []Button{{Text: "Не тренировался", Act: "skip"}}
	if len(w.Picked) > 0 {
		last = append(last, Button{Text: "Дальше", Act: "next", Main: true})
	}
	v.Rows = append(v.Rows, last)
}

func (w *Workout) viewMore(v *View) {
	v.Text = "Какая ещё группа?"
	buttons := []Button{}
	for i, name := range w.Others[:min(len(w.Others), groupsShown)] {
		buttons = append(buttons, Button{Text: name, Act: "a" + strconv.Itoa(i)})
	}
	v.Rows = append(pairs(buttons), []Button{{Text: "Назад", Act: "back"}})
}

func (w *Workout) viewGroup(v *View) {
	g := w.current()
	if g == nil {
		return
	}
	v.Title = fmt.Sprintf("%d из %d. %s", w.Step+1, len(w.Picked), g.Name)
	done := g.DoneExercises()
	v.Text = "Что делал?"
	if g.Planned > 0 {
		v.Text = fmt.Sprintf("По плану %s. Что делал?", setsText(g.Planned))
	}
	if len(done) > 0 {
		v.Text = fmt.Sprintf("Отмечено %s", setsText(g.Total()))
		if g.Planned > 0 && g.Total() != g.Planned {
			v.Text += fmt.Sprintf(", по плану %d", g.Planned)
		}
		v.Text += "."
		if !w.NoWeights {
			v.Text += " Нажми на упражнение, чтобы указать вес."
		}
	}
	shown := 0
	free := []Button{}
	for i, e := range g.Exercises {
		index := strconv.Itoa(i)
		if e.Picked {
			v.Rows = append(v.Rows, []Button{{Text: "−", Act: "m" + index}, {Text: e.line(!w.NoWeights), Act: "e" + index, On: check(true)}, {Text: "+", Act: "p" + index}})
			continue
		}
		if shown < exercisesShown || g.All {
			free = append(free, Button{Text: e.Name, Act: "e" + index, On: check(false)})
			shown++
		}
	}
	for _, b := range free {
		v.Rows = append(v.Rows, []Button{b})
	}
	if len(done) == 0 {
		v.Rows = append(v.Rows, []Button{{Text: "−", Act: "s-"}, {Text: setsText(g.Sets), Act: "s+"}, {Text: "+", Act: "s+"}})
	}
	if len(g.Exercises)-len(done) > exercisesShown {
		text := "Ещё упражнения"
		if g.All {
			text = "Свернуть список"
		}
		v.Rows = append(v.Rows, []Button{{Text: text, Act: "page"}})
	}
	next := "Дальше"
	if w.Step+1 == len(w.Picked) {
		next = "Записать"
	}
	v.Rows = append(v.Rows, []Button{{Text: "Назад", Act: "back"}, {Text: next, Act: "next", Main: true}})
}

func (e Exercise) line(weights bool) string {
	text := e.Name
	if e.Sets > 0 {
		text += " · " + strconv.Itoa(e.Sets)
	}
	if figures := e.figures(); weights && figures != "" {
		text += " · " + figures
	}
	return text
}

func (e Exercise) figures() string {
	if len(e.BySet) > 0 {
		parts := make([]string, 0, len(e.BySet))
		for _, s := range e.BySet {
			parts = append(parts, s.figures())
		}
		return strings.Join(parts, ", ")
	}
	if e.Weight > 0 {
		return Figures(e.Weight, e.Reps)
	}
	return ""
}

var setKinds = map[string]string{"warmup": " разм.", "max": " макс."}

func (s Set) figures() string {
	text := number(s.Weight)
	if s.Reps > 0 {
		text += "×" + strconv.Itoa(s.Reps)
	}
	return text + setKinds[s.Kind]
}

func Figures(weight float64, reps int) string {
	if reps == 0 {
		return number(weight) + " кг"
	}
	return fmt.Sprintf("%s кг × %d", number(weight), reps)
}

func (w *Workout) viewExercise(v *View) {
	g := w.current()
	if g == nil || w.At >= len(g.Exercises) {
		return
	}
	e := g.Exercises[w.At]
	v.Title = e.Name
	now := Set{Weight: e.Weight, Reps: e.Reps}
	if len(e.BySet) > 0 {
		w.SetAt = min(w.SetAt, len(e.BySet)-1)
		now = e.BySet[w.SetAt]
		v.Text = fmt.Sprintf("Подход %d из %d: %s кг × %d", w.SetAt+1, len(e.BySet), number(now.Weight), now.Reps)
	} else {
		v.Text = fmt.Sprintf("%s, в среднем %s кг × %d", setsText(e.Sets), number(now.Weight), now.Reps)
	}
	if e.Last != "" {
		v.Text += "\nПрошлый раз " + e.Last
	}
	v.Rows = [][]Button{
		{{Text: "−10", Act: "w-10"}, {Text: "−2,5", Act: "w-2.5"}, {Text: "−1", Act: "w-1"}, {Text: "+1", Act: "w1"}, {Text: "+2,5", Act: "w2.5"}, {Text: "+10", Act: "w10"}},
		{{Text: "−1 повтор", Act: "r-1"}, {Text: "+1 повтор", Act: "r1"}, {Text: "+5", Act: "r5"}},
		{{Text: "−1 подход", Act: "s-"}, {Text: "+1 подход", Act: "s+"}},
	}
	if len(e.BySet) > 0 {
		row := []Button{}
		for i := range e.BySet {
			row = append(row, Button{Text: strconv.Itoa(i + 1), Act: "n" + strconv.Itoa(i), On: check(i == w.SetAt)})
			if len(row) == 5 {
				v.Rows = append(v.Rows, row)
				row = []Button{}
			}
		}
		if len(row) > 0 {
			v.Rows = append(v.Rows, row)
		}
	}
	v.Rows = append(v.Rows,
		[]Button{{Text: "Каждый подход отдельно", Act: "by", On: check(len(e.BySet) > 0)}},
		[]Button{{Text: "Готово", Act: "ok", Main: true}})
}

func knownSets(sets int) string {
	if sets == 0 {
		return ""
	}
	return setsText(sets)
}

func withDetails(name, mark string, details ...string) string {
	known := slices.DeleteFunc(details, func(d string) bool { return d == "" })
	if len(known) == 0 {
		return name
	}
	return name + mark + strings.Join(known, ", ")
}

func (w *Workout) viewDone(v *View) {
	total := 0
	var lines []string
	for i, g := range w.Done() {
		total += g.Total()
		lines = append(lines, withDetails(fmt.Sprintf("%d. %s", i+1, g.Name), " — ", knownSets(g.Total())))
		for _, e := range g.DoneExercises() {
			lines = append(lines, withDetails("   "+e.Name, ": ", knownSets(e.Sets), e.figures(), e.Note))
		}
	}
	var missed []string
	for _, g := range w.Missed() {
		missed = append(missed, g.Name)
	}
	if len(missed) > 0 {
		lines = append(lines, "Не делал: "+strings.Join(missed, ", "))
	}
	v.Text = strings.Join(lines, "\n")
	v.Note = "Записано в историю."
	if total > 0 {
		v.Note = fmt.Sprintf("Записано в историю, всего %s.", setsText(total))
	}
	v.Rows = [][]Button{{{Text: "Исправить", Act: "edit"}}}
}
