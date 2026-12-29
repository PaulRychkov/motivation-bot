package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const everyDay = "all"

func (r rule) repeats() bool { return r.RecurrenceKind != "" && r.RecurrenceKind != "once" }

func (r rule) dayCopy() (ruleID, day string, ok bool) {
	return tasksclient.ChangedDay(r.Source, r.ExternalID)
}

func (r rule) isDayCopy() bool {
	_, _, ok := r.dayCopy()
	return ok
}

func (r rule) copies(ruleID string) bool {
	of, _, ok := r.dayCopy()
	return ok && of == ruleID
}

func (r rule) slotText() string {
	if at := timeRange(r.StartTimeMinutes, r.EstimatedDurationMinutes); at != "" {
		return at
	}
	if r.EffortMinutes != nil {
		return fmt.Sprintf("объём %d мин", *r.EffortMinutes)
	}
	return "без времени"
}

func (r rule) repeatWords() string {
	p := r.RecurrenceParams
	switch r.RecurrenceKind {
	case "once":
		return "разовая"
	case "daily":
		return "каждый день"
	case "weekdays":
		return "по будням"
	case "weekends":
		return "по выходным"
	case "days_of_week":
		if p != nil {
			names := make([]string, 0, len(p.Days))
			for _, d := range p.Days {
				names = append(names, weekdayShort[d%7])
			}
			return "по дням: " + strings.Join(names, ", ")
		}
	case "every_n_days":
		if p != nil && p.N != nil {
			return fmt.Sprintf("раз в %d дн.", *p.N)
		}
	case "every_n_weeks":
		if p != nil && p.N != nil {
			return fmt.Sprintf("раз в %d нед.", *p.N)
		}
	case "monthly":
		if p != nil && p.DayOfMonth != nil {
			return fmt.Sprintf("каждый месяц %d числа", *p.DayOfMonth)
		}
		return "каждый месяц"
	}
	return r.repeatText()
}

type ruleField struct {
	name string
	of   func(rule) string
}

func yesNo(v bool) string {
	if v {
		return "да"
	}
	return "нет"
}

func orNone(v string) string {
	if v == "" {
		return "нет"
	}
	return v
}

var ruleFields = []ruleField{
	{"название", func(r rule) string { return r.Title }},
	{"время", func(r rule) string { return orNone(timeRange(r.StartTimeMinutes, r.EstimatedDurationMinutes)) }},
	{"объём", func(r rule) string {
		if r.EffortMinutes == nil {
			return "нет"
		}
		return strconv.Itoa(*r.EffortMinutes) + " мин"
	}},
	{"повторение", rule.repeatWords},
	{"дата", func(r rule) string {
		if r.repeats() {
			return "по правилу"
		}
		return r.StartDate
	}},
	{"дедлайн", func(r rule) string {
		if r.Due == nil {
			return "нет"
		}
		return *r.Due
	}},
	{"помидоры", func(r rule) string { return yesNo(r.RequiresPomodoro) }},
	{"перенос пропущенного", func(r rule) string { return yesNo(r.Reschedulable) }},
	{"вопрос о начале", func(r rule) string { return yesNo(r.ConfirmStart) }},
	{"приоритет", func(r rule) string { return strconv.Itoa(r.Priority) }},
	{"тема", func(r rule) string {
		if r.Topic == nil {
			return "нет"
		}
		return r.Topic.Name
	}},
	{"вид", func(r rule) string { return r.ActivityKind }},
	{"описание", func(r rule) string { return orNone(r.Description) }},
	{"включена", func(r rule) string { return yesNo(r.IsActive) }},
}

func ruleChanges(before, after rule, unchanged ...string) []string {
	out := []string{}
	for _, f := range ruleFields {
		was, now := f.of(before), f.of(after)
		if was != now && !slices.Contains(unchanged, f.name) {
			out = append(out, f.name+": "+was+" → "+now)
		}
	}
	return out
}

func (in taskArgs) changesADay() bool {
	return in.StartTime != "" || in.EndTime != "" || in.DurationMinutes != nil || in.EffortMinutes != nil || in.Title != "" || in.Date != ""
}

func (in taskArgs) changesTheRule() bool {
	return in.Repeat != "" || len(in.Days) > 0 || in.EveryN != nil || in.DayOfMonth != nil || in.Due != "" || in.IsActive != nil || in.Reschedulable != nil
}

func withoutReplaced(list []occurrence) []occurrence {
	replaced := map[string]bool{}
	for _, o := range list {
		if o.Task == nil {
			continue
		}
		if ruleID, day, ok := o.Task.dayCopy(); ok && o.Date == day {
			replaced[tasksclient.DayChangeID(ruleID, day)] = true
		}
	}
	return slices.DeleteFunc(list, func(o occurrence) bool {
		return o.Status == statusSkipped && replaced[tasksclient.DayChangeID(o.TaskID, o.Date)]
	})
}

func dayChangesSince(all []rule, ruleID, today string) []string {
	out := []string{}
	for _, r := range all {
		if r.copies(ruleID) && r.StartDate >= today {
			out = append(out, fmt.Sprintf("%s: «%s» %s", dayWords(r.StartDate), r.Title, r.slotText()))
		}
	}
	sort.Strings(out)
	return out
}

func originals(all []rule) []rule {
	return slices.DeleteFunc(slices.Clone(all), rule.isDayCopy)
}

func (t *tasksAPI) dayCopies(ctx context.Context, ruleID string) ([]rule, error) {
	all, err := t.tasks(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.DeleteFunc(all, func(r rule) bool { return !r.copies(ruleID) })
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartDate < out[j].StartDate })
	return out, nil
}

func (t *tasksAPI) todays(ctx context.Context, r rule) (rule, error) {
	if !r.repeats() {
		return r, nil
	}
	today, err := t.date("")
	if err != nil {
		return rule{}, err
	}
	copies, err := t.dayCopies(ctx, r.ID)
	if err != nil {
		return rule{}, err
	}
	for _, c := range copies {
		if c.StartDate == today && c.IsActive {
			return c, nil
		}
	}
	return r, nil
}

func (t *tasksAPI) ruleByID(ctx context.Context, id string) (rule, bool, error) {
	all, err := t.tasks(ctx)
	if err != nil {
		return rule{}, false, err
	}
	i := slices.IndexFunc(all, func(r rule) bool { return r.ID == id })
	if i < 0 {
		return rule{}, false, nil
	}
	return all[i], true, nil
}

func (t *tasksAPI) changeScope(ctx context.Context, task rule, in taskArgs) (rule, string, error) {
	asked := strings.TrimSpace(in.ApplyTo)
	day := ""
	if asked != "" && asked != everyDay {
		parsed, err := t.date(asked)
		if err != nil {
			return rule{}, "", err
		}
		day = parsed
	}
	if ruleID, replaced, ok := task.dayCopy(); ok {
		original, found, err := t.ruleByID(ctx, ruleID)
		switch {
		case err != nil || !found:
			return task, "", err
		case asked == everyDay:
			return original, "", nil
		case day == "" || day == task.StartDate:
			return original, replaced, nil
		}
		return original, day, nil
	}
	switch {
	case !task.repeats() || asked == everyDay:
		return task, "", nil
	case day != "":
		return task, day, nil
	case in.changesADay() && !in.changesTheRule():
		return rule{}, "", fmt.Errorf("«%s» повторяется (%s), поэтому ничего не изменено. Только в один день («сегодня начну позже», «завтра в 9») — повтори с apply_to=этот день. Навсегда, для всех дней, — apply_to=all", task.Title, task.repeatWords())
	}
	return task, "", nil
}

func (t *tasksAPI) notTwice(ctx context.Context, body map[string]any) (string, error) {
	day, _ := body["start_date"].(string)
	title, _ := body["title"].(string)
	occs, err := t.occurrences(ctx, day, "")
	if err != nil {
		return "", err
	}
	note := ""
	if start, timed := currentInt(body["start_time_minutes"]); timed {
		if work, ok := volumeWork(occs, title); ok {
			title = makeReminder(body, work.Title)
			note = fmt.Sprintf("это напоминание в %s рядом с «%s» (объём %d мин): само дело, его объём и помидоры не изменены", clockText(start), work.Title, *work.EffortMinutes)
		}
	}
	if kind, _ := body["recurrence_kind"].(string); kind != "once" {
		return note, nil
	}
	for _, o := range occs {
		if o.Task != nil && o.Status == statusPending && sameName(o.Task.Title, title) {
			return "", fmt.Errorf("на %s «%s» уже стоит (%s), вторую не создаю. Другое время или длительность только в этот день — tasks_update_task с apply_to=%s; правда нужна ещё одна — дай ей другое название", dayWords(day), o.Task.Title, o.Task.slotText(), day)
		}
	}
	return note, nil
}

func volumeWork(occs []occurrence, title string) (rule, bool) {
	var found rule
	for _, o := range occs {
		if o.Task == nil || o.Status == statusSkipped || !sameName(o.Task.Title, title) {
			continue
		}
		if o.Task.StartTimeMinutes != nil || o.Task.EffortMinutes == nil {
			return rule{}, false
		}
		found = *o.Task
	}
	return found, found.ID != ""
}

func makeReminder(body map[string]any, work string) string {
	title := "Напоминание: " + work
	body["title"] = title
	body["estimated_duration_minutes"] = logic.MomentMaxMin
	body["requires_pomodoro"] = false
	body["confirm_start"] = false
	return title
}

func sameName(a, b string) bool {
	bare := func(s string) string {
		if i := strings.LastIndex(s, "("); i > 0 && strings.HasSuffix(strings.TrimSpace(s), ")") {
			s = s[:i]
		}
		return strings.ToLower(strings.TrimSpace(s))
	}
	return bare(a) == bare(b)
}

func (t *tasksAPI) changeRule(ctx context.Context, task rule, in taskArgs) (string, error) {
	current, err := t.c.getObject(ctx, "/api/v1/tasks/"+task.ID)
	if err != nil {
		return "", err
	}
	body, err := t.input(ctx, in, current)
	if err != nil {
		return "", err
	}
	raw, err := t.c.do(ctx, http.MethodPut, "/api/v1/tasks/"+task.ID, body)
	if err != nil {
		return "", err
	}
	var after rule
	if err := json.Unmarshal(raw, &after); err != nil || after.ID == "" {
		return string(raw), nil
	}
	out := map[string]any{"status": "изменена", "task": after.view(), "changed": ruleChanges(task, after), "applies_to": after.coverage()}
	if err := t.noteDayChanges(ctx, after, out); err != nil {
		return "", err
	}
	return MustJSON(out), nil
}

func (r rule) coverage() string {
	switch {
	case !r.IsActive:
		return "задача выключена: с сегодняшнего дня не появляется"
	case r.repeats():
		return "все дни по правилу (" + r.repeatWords() + "), начиная с сегодня; прошедшие дни не меняются"
	}
	return "разовая задача, только " + dayWords(r.StartDate)
}

func (t *tasksAPI) noteDayChanges(ctx context.Context, task rule, out map[string]any) error {
	today, err := t.date("")
	if err != nil {
		return err
	}
	copies, err := t.dayCopies(ctx, task.ID)
	if err != nil {
		return err
	}
	var kept, removed []string
	for _, c := range copies {
		if c.StartDate < today {
			continue
		}
		line := fmt.Sprintf("%s: «%s» %s", dayWords(c.StartDate), c.Title, c.slotText())
		if task.IsActive {
			kept = append(kept, line)
			continue
		}
		if _, err := t.c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+c.ID, nil); err != nil {
			return fmt.Errorf("задача выключена, но разовая на %s осталась (%s): %w", dayWords(c.StartDate), c.ID, err)
		}
		removed = append(removed, line)
	}
	if len(kept) > 0 {
		out["day_changes_kept"] = kept
	}
	if len(removed) > 0 {
		out["day_changes_removed"] = removed
	}
	return nil
}

func (t *tasksAPI) changeDay(ctx context.Context, original rule, day string, in taskArgs) (string, error) {
	today, err := t.date("")
	if err != nil {
		return "", err
	}
	target := day
	if in.Date != "" {
		if target, err = t.date(in.Date); err != nil {
			return "", err
		}
	}
	switch {
	case in.changesTheRule():
		return "", fmt.Errorf("повторение, дедлайн, выключение и перенос пропущенного — свойства самого правила, на один день они не задаются: apply_to=all")
	case day < today || target < today:
		return "", fmt.Errorf("прошедший день не меняется; отметки за него ставит tasks_mark")
	}
	copies, err := t.dayCopies(ctx, original.ID)
	if err != nil {
		return "", err
	}
	for _, c := range copies {
		if _, replaced, _ := c.dayCopy(); replaced == day {
			return t.updateDayCopy(ctx, original, c, day, in)
		}
	}
	return t.replaceDay(ctx, original, day, target, in)
}

func (t *tasksAPI) freeOn(ctx context.Context, original rule, target string) error {
	occs, err := t.occurrences(ctx, target, original.ID)
	if err != nil {
		return err
	}
	if len(occs) > 0 && occs[0].Status != statusSkipped {
		return fmt.Errorf("на %s «%s» и так стоит, перенос дал бы две. Поменять её в тот день — apply_to=%s, а этот день пропустить — tasks_mark action=skip", dayWords(target), original.Title, target)
	}
	return nil
}

func changeable(occs []occurrence, title string) error {
	if len(occs) == 0 {
		return nil
	}
	switch occs[0].Status {
	case statusCompleted:
		return fmt.Errorf("«%s» за %s уже отмечена сделанной: менять нечего", title, dayWords(occs[0].Date))
	case statusSkipped:
		return fmt.Errorf("«%s» за %s отмечена пропущенной, поэтому ничего не изменено: сначала tasks_mark action=reopen", title, dayWords(occs[0].Date))
	}
	return nil
}

func dayBase(current map[string]any, ruleID, day string) map[string]any {
	base := maps.Clone(current)
	base["recurrence_kind"] = "once"
	base["recurrence_params"] = nil
	base["start_date"] = day
	base["due"] = nil
	base["source"] = tasksclient.DayChangeSource
	base["external_id"] = tasksclient.DayChangeID(ruleID, day)
	base["progress"] = "needs_action"
	base["is_active"] = true
	return base
}

func (t *tasksAPI) replaceDay(ctx context.Context, original rule, day, target string, in taskArgs) (string, error) {
	occs, err := t.occurrences(ctx, day, original.ID)
	if err != nil {
		return "", err
	}
	if len(occs) == 0 {
		return "", fmt.Errorf("на %s «%s» не стоит: она повторяется %s. Разовое дело на этот день — tasks_create_task", dayWords(day), original.Title, original.repeatWords())
	}
	if err := changeable(occs, original.Title); err != nil {
		return "", err
	}
	in.Date = ""
	if target != day {
		if err := t.freeOn(ctx, original, target); err != nil {
			return "", err
		}
		in.Date = target
	}
	current, err := t.c.getObject(ctx, "/api/v1/tasks/"+original.ID)
	if err != nil {
		return "", err
	}
	body, err := t.input(ctx, in, dayBase(current, original.ID, day))
	if err != nil {
		return "", err
	}
	raw, err := t.c.do(ctx, http.MethodPost, "/api/v1/tasks", body)
	if err != nil {
		return "", err
	}
	var made rule
	if err := json.Unmarshal(raw, &made); err != nil || made.ID == "" {
		return "", fmt.Errorf("задача на этот день не создана: %s", raw)
	}
	if _, err := t.c.do(ctx, http.MethodPost, "/api/v1/occurrences/"+occs[0].ID+"/skip", map[string]any{}); err != nil {
		if _, undo := t.c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+made.ID, nil); undo != nil {
			return "", fmt.Errorf("обычная задача этого дня не снята (%v), и новую %s убрать не вышло: на %s стоят обе, удали новую", err, made.ID, dayWords(day))
		}
		return "", fmt.Errorf("обычную задачу этого дня не удалось снять, ничего не изменено: %w", err)
	}
	return t.dayResult(original, original, made, day, t.carryProgress(ctx, made.ID, target, occs[0].ProgressMinutes)), nil
}

func (t *tasksAPI) carryProgress(ctx context.Context, taskID, day string, minutes int) string {
	if minutes <= 0 {
		return ""
	}
	occs, err := t.occurrences(ctx, day, taskID)
	if err == nil && len(occs) > 0 {
		if _, err = t.c.do(ctx, http.MethodPost, "/api/v1/occurrences/"+occs[0].ID+"/progress", map[string]any{"minutes": minutes}); err == nil {
			return ""
		}
	}
	return fmt.Sprintf("уже записанные %d мин остались на обычной задаче этого дня, на новую не перенесены", minutes)
}

func (t *tasksAPI) updateDayCopy(ctx context.Context, original, was rule, day string, in taskArgs) (string, error) {
	occs, err := t.occurrences(ctx, was.StartDate, was.ID)
	if err != nil {
		return "", err
	}
	if err := changeable(occs, was.Title); err != nil {
		return "", err
	}
	if in.Date != "" {
		target, err := t.date(in.Date)
		if err != nil {
			return "", err
		}
		if target != was.StartDate && target != day {
			if err := t.freeOn(ctx, original, target); err != nil {
				return "", err
			}
		}
	}
	current, err := t.c.getObject(ctx, "/api/v1/tasks/"+was.ID)
	if err != nil {
		return "", err
	}
	body, err := t.input(ctx, in, current)
	if err != nil {
		return "", err
	}
	raw, err := t.c.do(ctx, http.MethodPut, "/api/v1/tasks/"+was.ID, body)
	if err != nil {
		return "", err
	}
	var now rule
	if err := json.Unmarshal(raw, &now); err != nil || now.ID == "" {
		return string(raw), nil
	}
	return t.dayResult(original, was, now, day, ""), nil
}

func (t *tasksAPI) dayResult(original, before, after rule, day, note string) string {
	status := "изменено только на " + dayWords(day)
	if after.StartDate != "" && after.StartDate != day {
		status = fmt.Sprintf("перенесено с %s на %s, только этот раз", dayWords(day), dayWords(after.StartDate))
	}
	out := map[string]any{
		"status":     status,
		"task_id":    after.ID,
		"now":        fmt.Sprintf("«%s» %s", after.Title, after.slotText()),
		"changed":    ruleChanges(before, after, "повторение", "дата"),
		"other_days": fmt.Sprintf("не тронуты: «%s» %s, %s", original.Title, original.repeatWords(), original.slotText()),
	}
	if note != "" {
		out["warning"] = note
	}
	return MustJSON(out)
}

func (t *tasksAPI) cancelDayChange(ctx context.Context, changed rule) (string, error) {
	ruleID, day, _ := changed.dayCopy()
	if _, err := t.c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+changed.ID, nil); err != nil {
		return "", err
	}
	occs, err := t.occurrences(ctx, day, ruleID)
	if err != nil {
		return "", err
	}
	if len(occs) > 0 && occs[0].Status == statusSkipped {
		if _, err := t.c.do(ctx, http.MethodPost, "/api/v1/occurrences/"+occs[0].ID+"/reopen", map[string]any{}); err != nil {
			return "", fmt.Errorf("разовое изменение убрано, но обычная задача на %s осталась отмеченной пропущенной: tasks_mark action=reopen (%w)", dayWords(day), err)
		}
	}
	out := map[string]any{"status": "разовое изменение отменено, " + dayWords(day) + " снова по обычному правилу", "removed": changed.Title}
	if original, found, err := t.ruleByID(ctx, ruleID); err == nil && found {
		out["now"] = fmt.Sprintf("«%s» %s", original.Title, original.slotText())
	}
	return MustJSON(out), nil
}

func (t *tasksAPI) dayNotes(ctx context.Context, occs []occurrence) (map[string]string, error) {
	concerned := slices.ContainsFunc(occs, func(o occurrence) bool {
		return o.Status == statusSkipped || (o.Task != nil && o.Task.isDayCopy())
	})
	notes := map[string]string{}
	if !concerned {
		return notes, nil
	}
	all, err := t.tasks(ctx)
	if err != nil {
		return nil, err
	}
	rules := map[string]rule{}
	for _, r := range all {
		rules[r.ID] = r
	}
	for _, o := range occs {
		if o.Task != nil {
			if ruleID, _, ok := o.Task.dayCopy(); ok {
				if original, found := rules[ruleID]; found {
					notes[o.ID] = "изменена только на этот день; обычно: " + original.Title + " " + original.slotText()
				}
				continue
			}
		}
		if o.Status != statusSkipped {
			continue
		}
		for _, r := range all {
			if _, replaced, _ := r.dayCopy(); r.copies(o.TaskID) && replaced == o.Date {
				notes[o.ID] = "перенесена на " + dayWords(r.StartDate) + " только этот раз"
			}
		}
	}
	return notes, nil
}
