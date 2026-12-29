package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// taskInputKeys are the fields of a task rule in the tasks REST API (PUT /api/v1/tasks/{id} replaces all of them).
var taskInputKeys = []string{
	"title", "description", "topic_id", "source", "external_id", "recurrence_kind", "recurrence_params",
	"start_date", "due", "start_time_minutes", "estimated_duration_minutes", "effort_minutes", "all_day",
	"requires_pomodoro", "activity_kind", "confirm_start", "measured_by", "reschedulable", "priority", "progress",
	"is_active",
}

var repeatKinds = []string{"once", "daily", "weekdays", "weekends", "days_of_week", "every_n_days", "every_n_weeks", "monthly"}

// Clock gives the tools the user's local date, so "today" and "tomorrow" mean the user's days.
type Clock func() time.Time

// NewTasksTools is the task planner as the dialog sees it: a few tools with plain arguments (a task by its title,
// times as HH:MM, dates as YYYY-MM-DD or "сегодня"/"завтра") on top of the tasks REST API.
func NewTasksTools(base string, now Clock, options ...TaskOption) *Static {
	t := &tasksAPI{c: newRestClient("tasks", base), now: now}
	for _, option := range options {
		option(t)
	}
	s := NewStatic()

	s.Add("tasks_list_day",
		"Задачи на день со статусами (pending — не сделано, completed, skipped, missed) и id. По умолчанию — сегодня; для «что у меня завтра» передай date=завтра.",
		obj(map[string]any{
			"date": prop("string", "YYYY-MM-DD, «сегодня» или «завтра»"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			date, err := t.date(in.Date)
			if err != nil {
				return "", err
			}
			occs, err := t.occurrences(ctx, date, "")
			if err != nil {
				return "", err
			}
			notes, err := t.dayNotes(ctx, occs)
			if err != nil {
				return "", err
			}
			out := make([]dayEntry, 0, len(occs))
			for _, o := range occs {
				e := o.entry()
				e.Note = notes[o.ID]
				out = append(out, e)
			}
			sort.SliceStable(out, func(i, j int) bool { return out[i].sortKey() < out[j].sortKey() })
			return MustJSON(map[string]any{"date": date, "tasks": out}), nil
		})

	s.Add("tasks_find",
		"Найти задачи-правила по части названия (пусто — все активные): id, время или объём, повторение, тема, приоритет. С query ещё last_worked — когда этим делом занимались в последний раз и сколько дней назад (помидоры и прогресс за всю историю): на «когда последний раз» и «сколько дней не двигается», и чтобы перепроверить такое число, хватает этого вызова.",
		obj(map[string]any{
			"query":            prop("string", "часть названия"),
			"include_inactive": prop("boolean", "показать и выключенные"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Query           string `json:"query"`
				IncludeInactive bool   `json:"include_inactive"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			all, err := t.tasks(ctx)
			if err != nil {
				return "", err
			}
			q := strings.ToLower(strings.TrimSpace(in.Query))
			out := []ruleView{}
			today, err := t.date("")
			if err != nil {
				return "", err
			}
			var found []rule
			for _, task := range originals(all) {
				if !task.IsActive && !in.IncludeInactive {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(task.Title), q) {
					continue
				}
				found = append(found, task)
			}
			worked := map[string]string{}
			if q != "" {
				if worked, err = t.lastWorked(ctx, all, found); err != nil {
					return "", err
				}
			}
			for _, task := range found[:min(len(found), 40)] {
				v := task.view()
				v.DayChanges = dayChangesSince(all, task.ID, today)
				v.LastWorked = worked[task.ID]
				out = append(out, v)
			}
			return MustJSON(out), nil
		})

	s.Add("tasks_create_task",
		"Создать задачу. Событие в конкретное время (зал, встреча, дорога) — start_time и end_time или duration_minutes; помидоры на нём не нужны. Работа, которую делают помидорами (английский, поиск работы), — effort_minutes без времени. Напомнить в час о такой работе — то же название и start_time: получится напоминание на 5 мин, сама работа не меняется. По умолчанию разовая на сегодня.",
		obj(taskProps(false), "title"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in taskArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Title) == "" {
				return "", fmt.Errorf("нужно название задачи (title)")
			}
			body, err := t.input(ctx, in, nil)
			if err != nil {
				return "", err
			}
			note, err := t.notTwice(ctx, body)
			if err != nil {
				return "", err
			}
			raw, err := t.c.do(ctx, http.MethodPost, "/api/v1/tasks", body)
			if err != nil {
				return "", err
			}
			return t.saved(raw, "создана", note)
		})

	updateProps := taskProps(true)
	updateProps["task"] = prop("string", "название задачи или её id")
	updateProps["apply_to"] = prop("string", "для повторяющейся задачи при смене времени, длительности, объёма, названия или даты обязательно: «сегодня», «завтра» или YYYY-MM-DD — только этот день, остальные не меняются; all — само правило, все дни")
	s.Add("tasks_update_task",
		"Изменить задачу: время, длительность, объём, дату, повторение, название, тему, приоритет, выключить (is_active=false). Передавай только то, что меняется. Перенести разовую задачу на другой день — date. Перенести событие на другое время — start_time: событие без помидоров сдвигается целиком. У рабочего окна с помидорами один start_time меняет только начало, конец остаётся; перенести окно целиком — start_time и end_time. Изменить повторяющуюся в один день («сегодня начну в 11», «завтра на два часа позже») — apply_to с этим днём, а не правка правила и не новая задача.",
		obj(updateProps, "task"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in taskArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			task, err := t.resolve(ctx, in.Task)
			if err != nil {
				return "", err
			}
			target, day, err := t.changeScope(ctx, task, in)
			if err != nil {
				return "", err
			}
			if day != "" {
				return t.changeDay(ctx, target, day, in)
			}
			return t.changeRule(ctx, target, in)
		})

	s.Add("tasks_delete_task",
		"Удалить задачу навсегда со всеми днями. Только если пользователь прямо просит удалить; «убери на время» — tasks_update_task с is_active=false.",
		obj(map[string]any{"task": prop("string", "название задачи или её id")}, "task"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Task string `json:"task"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			task, err := t.resolve(ctx, in.Task)
			if err != nil {
				return "", err
			}
			if task.isDayCopy() {
				return t.cancelDayChange(ctx, task)
			}
			copies, err := t.dayCopies(ctx, task.ID)
			if err != nil {
				return "", err
			}
			if _, err := t.c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+task.ID, nil); err != nil {
				return "", err
			}
			for _, c := range copies {
				if _, err := t.c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+c.ID, nil); err != nil {
					return "", fmt.Errorf("задача удалена, но разовая на %s осталась (%s): %w", dayWords(c.StartDate), c.ID, err)
				}
			}
			return MustJSON(map[string]any{"status": "удалена", "task_id": task.ID, "title": task.Title}), nil
		})

	t.addMark(s)
	t.addShift(s)

	s.Add("tasks_reschedule_missed",
		"Сдвинуть пропущенные дни переносимой задачи (повторения из learning, разовые задачи) на сегодня и дальше. Ежедневные задачи не переносятся.",
		obj(map[string]any{"task": prop("string", "название задачи или её id")}, "task"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Task string `json:"task"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			task, err := t.resolve(ctx, in.Task)
			if err != nil {
				return "", err
			}
			raw, err := t.c.do(ctx, http.MethodPost, "/api/v1/tasks/"+task.ID+"/reschedule-missed", map[string]any{})
			return string(raw), err
		})

	s.Add("tasks_topics",
		"Темы задач (дерево): list — показать; create — новая (name, parent); rename — переименовать (topic, name); move — под другую тему (topic, parent; пусто — в корень); archive — скрыть; delete — удалить (только по прямой просьбе).",
		obj(map[string]any{
			"action": enumProp([]string{"list", "create", "rename", "move", "archive", "delete"}, ""),
			"topic":  prop("string", "название темы или её id"),
			"name":   prop("string", "новое название"),
			"parent": prop("string", "название или id родительской темы"),
		}, "action"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action, Topic, Name, Parent string
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return t.topicsAction(ctx, in.Action, in.Topic, in.Name, in.Parent)
		})

	return s
}

func enumProp(values []string, description string) map[string]any {
	p := map[string]any{"type": "string", "enum": values}
	if description != "" {
		p["description"] = description
	}
	return p
}

func taskProps(update bool) map[string]any {
	dateDesc := "день задачи: YYYY-MM-DD, «сегодня» или «завтра»; для повторяющейся — с какого дня"
	if update {
		dateDesc = "новый день (перенос разовой задачи): YYYY-MM-DD, «сегодня» или «завтра»"
	}
	return map[string]any{
		"title":             prop("string", "название"),
		"date":              prop("string", dateDesc),
		"start_time":        prop("string", "время начала HH:MM; «нет» — убрать время"),
		"end_time":          prop("string", "время конца HH:MM"),
		"duration_minutes":  prop("integer", "длительность события в минутах"),
		"effort_minutes":    prop("integer", "объём работы в минутах для задачи без времени; 0 — убрать объём"),
		"repeat":            enumProp(repeatKinds, "повторение; once — разовая"),
		"days":              map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "для days_of_week: 1 — понедельник … 7 — воскресенье"},
		"every_n":           prop("integer", "для every_n_days и every_n_weeks"),
		"day_of_month":      prop("integer", "для monthly"),
		"due":               prop("string", "дедлайн разовой задачи YYYY-MM-DD"),
		"requires_pomodoro": prop("boolean", "делается помидорами"),
		"priority":          prop("integer", "1..5, 1 — самый важный"),
		"topic":             prop("string", "название темы"),
		"description":       prop("string", "описание"),
		"reschedulable":     prop("boolean", "можно ли переносить пропущенное"),
		"confirm_start":     prop("boolean", "бот спросит, началось ли событие"),
		"activity_kind":     enumProp([]string{"useful", "unplanned", "rest"}, "useful — работа, unplanned — нужное (дорога), rest — отдых"),
		"is_active":         prop("boolean", "false — выключить задачу"),
	}
}

type taskArgs struct {
	Task             string `json:"task"`
	Title            string `json:"title"`
	Date             string `json:"date"`
	StartTime        string `json:"start_time"`
	EndTime          string `json:"end_time"`
	DurationMinutes  *int   `json:"duration_minutes"`
	EffortMinutes    *int   `json:"effort_minutes"`
	Repeat           string `json:"repeat"`
	Days             []int  `json:"days"`
	EveryN           *int   `json:"every_n"`
	DayOfMonth       *int   `json:"day_of_month"`
	Due              string `json:"due"`
	RequiresPomodoro *bool  `json:"requires_pomodoro"`
	Priority         *int   `json:"priority"`
	Topic            string `json:"topic"`
	Description      string `json:"description"`
	Reschedulable    *bool  `json:"reschedulable"`
	ConfirmStart     *bool  `json:"confirm_start"`
	ActivityKind     string `json:"activity_kind"`
	IsActive         *bool  `json:"is_active"`
	ApplyTo          string `json:"apply_to"`
}

type tasksAPI struct {
	c        *restClient
	pomodoro *restClient
	now      Clock
	said     *string
}

func (t *tasksAPI) today() time.Time {
	if t.now == nil {
		return time.Now()
	}
	return t.now()
}

// date turns the model's day into YYYY-MM-DD: empty is today, and the usual Russian and English words are understood.
func (t *tasksAPI) date(s string) (string, error) {
	return ParseDay(s, t.today())
}

// ParseDay reads a day as YYYY-MM-DD, DD.MM(.YYYY) or a word (сегодня, завтра, послезавтра, вчера) relative to now.
func ParseDay(s string, now time.Time) (string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch v {
	case "", "сегодня", "today":
		return day.Format("2006-01-02"), nil
	case "завтра", "tomorrow":
		return day.AddDate(0, 0, 1).Format("2006-01-02"), nil
	case "послезавтра":
		return day.AddDate(0, 0, 2).Format("2006-01-02"), nil
	case "вчера", "yesterday":
		return day.AddDate(0, 0, -1).Format("2006-01-02"), nil
	}
	if wd, ok := weekdayWord(v); ok {
		ahead := (int(wd) - int(day.Weekday()) + 7) % 7
		if ahead == 0 {
			ahead = 7
		}
		return day.AddDate(0, 0, ahead).Format("2006-01-02"), nil
	}
	if d, err := time.Parse("2006-01-02", v); err == nil {
		return d.Format("2006-01-02"), nil
	}
	if d, err := time.Parse("02.01.2006", v); err == nil {
		return d.Format("2006-01-02"), nil
	}
	if d, err := time.Parse("2.1", v); err == nil {
		d = time.Date(now.Year(), d.Month(), d.Day(), 0, 0, 0, 0, now.Location())
		if d.Before(day.AddDate(0, -6, 0)) {
			d = d.AddDate(1, 0, 0)
		}
		return d.Format("2006-01-02"), nil
	}
	return "", fmt.Errorf("не понял дату %q: нужен YYYY-MM-DD, «сегодня» или «завтра»", s)
}

var weekdayStems = []struct {
	stem string
	day  time.Weekday
}{
	{"понедельник", time.Monday}, {"вторник", time.Tuesday}, {"сред", time.Wednesday}, {"четверг", time.Thursday},
	{"пятниц", time.Friday}, {"суббот", time.Saturday}, {"воскресень", time.Sunday},
	{"monday", time.Monday}, {"tuesday", time.Tuesday}, {"wednesday", time.Wednesday}, {"thursday", time.Thursday},
	{"friday", time.Friday}, {"saturday", time.Saturday}, {"sunday", time.Sunday},
}

// weekdayWord reads "в пятницу", "среда", "в следующий вторник" as a weekday.
func weekdayWord(v string) (time.Weekday, bool) {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "во "), "в ")
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(v, "следующий "), "следующую "), "следующее ")
	for _, w := range weekdayStems {
		if strings.HasPrefix(v, w.stem) && len(v)-len(w.stem) <= 4 {
			return w.day, true
		}
	}
	return 0, false
}

// ParseClock reads HH:MM (also H, H.MM, HHMM) into minutes from midnight.
var spacedClock = regexp.MustCompile(`^(\d{1,2})\s*[\s:-]\s*(\d{2})$`)

func ParseClock(s string) (int, error) {
	v := strings.TrimSpace(strings.ReplaceAll(s, ".", ":"))
	if parts := spacedClock.FindStringSubmatch(v); parts != nil {
		v = parts[1] + ":" + parts[2]
	}
	var h, m int
	switch {
	case strings.Contains(v, ":"):
		if _, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil {
			return 0, fmt.Errorf("не понял время %q: нужен формат HH:MM", s)
		}
	case len(v) == 4:
		if _, err := fmt.Sscanf(v, "%2d%2d", &h, &m); err != nil {
			return 0, fmt.Errorf("не понял время %q: нужен формат HH:MM", s)
		}
	default:
		if _, err := fmt.Sscanf(v, "%d", &h); err != nil {
			return 0, fmt.Errorf("не понял время %q: нужен формат HH:MM", s)
		}
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("время %q вне суток", s)
	}
	return h*60 + m, nil
}

func clockText(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

func isNone(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "нет", "none", "null", "-", "убрать":
		return true
	}
	return false
}

// input builds the full task body for POST (current == nil) or PUT (current is the task as stored).
func (t *tasksAPI) input(ctx context.Context, in taskArgs, current map[string]any) (map[string]any, error) {
	body := map[string]any{}
	creating := current == nil
	for _, k := range taskInputKeys {
		if v, ok := current[k]; ok {
			body[k] = v
		}
	}
	changed := false
	set := func(k string, v any) { body[k] = v; changed = true }

	if s := strings.TrimSpace(in.Title); s != "" {
		set("title", s)
	}
	if in.Description != "" {
		set("description", in.Description)
	}

	repeat := strings.TrimSpace(in.Repeat)
	if creating && repeat == "" {
		switch {
		case len(in.Days) > 0:
			repeat = "days_of_week"
		default:
			repeat = "once"
		}
	}
	if repeat != "" {
		params, err := recurrenceParams(repeat, in)
		if err != nil {
			return nil, err
		}
		set("recurrence_kind", repeat)
		set("recurrence_params", params)
		if repeat != "once" {
			set("due", nil)
		}
	}
	kind, _ := body["recurrence_kind"].(string)

	if in.Date != "" {
		d, err := t.date(in.Date)
		if err != nil {
			return nil, err
		}
		set("start_date", d)
		if kind == "once" {
			if due, ok := body["due"].(string); ok && due != "" && due < d {
				set("due", d)
			}
		}
	} else if creating {
		d, _ := t.date("")
		set("start_date", d)
	}
	if in.Due != "" {
		if kind != "once" {
			return nil, fmt.Errorf("дедлайн бывает только у разовой задачи")
		}
		d, err := t.date(in.Due)
		if err != nil {
			return nil, err
		}
		set("due", d)
	}

	if err := timeKeepsEffort(in, body); err != nil {
		return nil, err
	}
	start, hasStart := currentInt(body["start_time_minutes"])
	lasts, _ := currentInt(body["estimated_duration_minutes"])
	endedAt := start + lasts
	switch {
	case isNone(in.StartTime):
		set("start_time_minutes", nil)
		set("estimated_duration_minutes", nil)
		set("confirm_start", false)
		set("measured_by", "")
		hasStart = false
	case in.StartTime != "":
		m, err := ParseClock(in.StartTime)
		if err != nil {
			return nil, err
		}
		start, hasStart = m, true
		set("start_time_minutes", m)
		set("effort_minutes", nil)
		if in.onlyStart() && isWorkWindow(body) && lasts > 0 {
			if m >= endedAt {
				return nil, fmt.Errorf("начало %s не раньше конца окна %s: передай и end_time", clockText(m), clockText(endedAt))
			}
			set("estimated_duration_minutes", endedAt-m)
		}
	}
	if in.EndTime != "" {
		if !hasStart {
			return nil, fmt.Errorf("end_time без start_time: укажи время начала")
		}
		end, err := ParseClock(in.EndTime)
		if err != nil {
			return nil, err
		}
		movedWhole := lasts > 0 && in.StartTime != "" && end == endedAt
		switch {
		case end > start:
			set("estimated_duration_minutes", end-start)
		case !movedWhole:
			return nil, fmt.Errorf("время конца %s не позже начала %s", in.EndTime, clockText(start))
		}
	}
	if in.DurationMinutes != nil {
		if *in.DurationMinutes <= 0 {
			return nil, fmt.Errorf("duration_minutes должно быть больше нуля")
		}
		if !hasStart {
			return nil, fmt.Errorf("длительность бывает у события со временем; для работы помидорами — effort_minutes")
		}
		set("estimated_duration_minutes", *in.DurationMinutes)
	}
	if in.EffortMinutes != nil {
		switch {
		case *in.EffortMinutes < 0:
			return nil, fmt.Errorf("effort_minutes — минуты объёма, 0 убирает цель")
		case *in.EffortMinutes == 0:
			set("effort_minutes", nil)
		default:
			set("effort_minutes", *in.EffortMinutes)
		}
	}

	if in.RequiresPomodoro != nil {
		set("requires_pomodoro", *in.RequiresPomodoro)
	} else if creating {
		set("requires_pomodoro", !hasStart)
	}
	if in.Priority != nil {
		if *in.Priority < 1 || *in.Priority > 5 {
			return nil, fmt.Errorf("priority: от 1 до 5")
		}
		set("priority", *in.Priority)
	}
	if in.Reschedulable != nil {
		set("reschedulable", *in.Reschedulable)
	} else if creating {
		set("reschedulable", kind == "once")
	}
	if in.ConfirmStart != nil {
		if *in.ConfirmStart && !hasStart {
			return nil, fmt.Errorf("confirm_start бывает только у события со временем")
		}
		set("confirm_start", *in.ConfirmStart)
	}
	if in.ActivityKind != "" {
		set("activity_kind", in.ActivityKind)
	}
	if in.IsActive != nil {
		set("is_active", *in.IsActive)
	} else if creating {
		set("is_active", true)
	}
	if in.Topic != "" {
		if isNone(in.Topic) {
			set("topic_id", nil)
		} else {
			topic, err := t.resolveTopic(ctx, in.Topic)
			if err != nil {
				return nil, err
			}
			set("topic_id", topic.ID)
		}
	}
	if !changed && !creating {
		return nil, fmt.Errorf("нечего менять: передай хотя бы одно поле")
	}
	if creating && body["start_time_minutes"] == nil {
		delete(body, "start_time_minutes")
	}
	return body, nil
}

func (in taskArgs) onlyStart() bool { return in.EndTime == "" && in.DurationMinutes == nil }

func isWorkWindow(body map[string]any) bool {
	pomodoro, _ := body["requires_pomodoro"].(bool)
	return pomodoro
}

func timeKeepsEffort(in taskArgs, body map[string]any) error {
	effort, _ := currentInt(body["effort_minutes"])
	start, timed := currentInt(body["start_time_minutes"])
	lasts, _ := currentInt(body["estimated_duration_minutes"])
	adds := in.EffortMinutes != nil && *in.EffortMinutes > 0
	moves := in.StartTime != "" && !isNone(in.StartTime)
	switch {
	case moves && adds:
		return fmt.Errorf("у задачи бывает либо время начала, либо объём effort_minutes, не оба сразу: выбери одно; нужно и то и другое — это две задачи")
	case moves && effort > 0 && in.EffortMinutes == nil:
		return fmt.Errorf("«%v» — задача на объём %d мин, а у задачи со временем начала объёма нет: цель по минутам пропала бы, поэтому ничего не изменено. Нужно напоминание к этой работе — tasks_create_task с тем же названием и start_time, эту не трогай. Павел сам меняет работу на событие по времени — повтори с effort_minutes=0", body["title"], effort)
	case adds && timed && !isNone(in.StartTime):
		at := timeRange(&start, &lasts)
		return fmt.Errorf("«%v» стоит по времени %s, у такой задачи объёма нет, поэтому ничего не изменено. Сделать её работой на объём вместо события — передай вместе с effort_minutes start_time=«нет»", body["title"], at)
	}
	return nil
}

func currentInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	}
	return 0, false
}

func recurrenceParams(kind string, in taskArgs) (any, error) {
	switch kind {
	case "once", "daily", "weekdays", "weekends":
		return nil, nil
	case "days_of_week":
		if len(in.Days) == 0 {
			return nil, fmt.Errorf("для days_of_week нужны days: 1 — понедельник … 7 — воскресенье")
		}
		for _, d := range in.Days {
			if d < 1 || d > 7 {
				return nil, fmt.Errorf("день недели %d вне 1..7", d)
			}
		}
		return map[string]any{"days": in.Days}, nil
	case "every_n_days", "every_n_weeks":
		if in.EveryN == nil || *in.EveryN < 1 {
			return nil, fmt.Errorf("для %s нужно every_n ≥ 1", kind)
		}
		return map[string]any{"n": *in.EveryN}, nil
	case "monthly":
		p := map[string]any{}
		if in.DayOfMonth != nil {
			p["day_of_month"] = *in.DayOfMonth
		}
		return p, nil
	}
	return nil, fmt.Errorf("неизвестное повторение %q: %s", kind, strings.Join(repeatKinds, ", "))
}

func (t *tasksAPI) saved(raw json.RawMessage, status string, notes ...string) (string, error) {
	var task rule
	if err := json.Unmarshal(raw, &task); err != nil || task.ID == "" {
		return string(raw), nil
	}
	out := map[string]any{"status": status, "task": task.view()}
	if note := strings.Join(notes, " "); note != "" {
		out["note"] = note
	}
	return MustJSON(out), nil
}

type topic struct {
	ID         string  `json:"id"`
	ParentID   *string `json:"parent_id"`
	Name       string  `json:"name"`
	IsArchived bool    `json:"is_archived"`
}

type rule struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	RecurrenceKind   string `json:"recurrence_kind"`
	RecurrenceParams *struct {
		Days       []int `json:"days"`
		N          *int  `json:"n"`
		DayOfMonth *int  `json:"day_of_month"`
	} `json:"recurrence_params"`
	StartDate                string  `json:"start_date"`
	Due                      *string `json:"due"`
	StartTimeMinutes         *int    `json:"start_time_minutes"`
	EstimatedDurationMinutes *int    `json:"estimated_duration_minutes"`
	EffortMinutes            *int    `json:"effort_minutes"`
	RequiresPomodoro         bool    `json:"requires_pomodoro"`
	Reschedulable            bool    `json:"reschedulable"`
	ConfirmStart             bool    `json:"confirm_start"`
	Priority                 int     `json:"priority"`
	IsActive                 bool    `json:"is_active"`
	Topic                    *topic  `json:"topic"`
	Source                   string  `json:"source"`
	ExternalID               string  `json:"external_id"`
	ActivityKind             string  `json:"activity_kind"`
	Description              string  `json:"description"`
}

type ruleView struct {
	TaskID        string   `json:"task_id"`
	Title         string   `json:"title"`
	Time          string   `json:"time,omitempty"`
	EffortMinutes int      `json:"effort_minutes,omitempty"`
	Repeat        string   `json:"repeat"`
	Date          string   `json:"date,omitempty"`
	Due           string   `json:"due,omitempty"`
	Pomodoro      bool     `json:"pomodoro"`
	Reschedulable bool     `json:"reschedulable"`
	Priority      int      `json:"priority,omitempty"`
	Topic         string   `json:"topic,omitempty"`
	Active        bool     `json:"active"`
	DayChanges    []string `json:"day_changes,omitempty"`
	LastWorked    string   `json:"last_worked,omitempty"`
}

func timeRange(start, duration *int) string {
	if start == nil {
		return ""
	}
	if duration == nil || *duration <= 0 {
		return clockText(*start)
	}
	return clockText(*start) + "–" + clockText((*start+*duration)%1440)
}

func (r rule) repeatText() string {
	s := r.RecurrenceKind
	if p := r.RecurrenceParams; p != nil {
		switch {
		case len(p.Days) > 0:
			s += fmt.Sprintf(" %v", p.Days)
		case p.N != nil:
			s += fmt.Sprintf(" n=%d", *p.N)
		case p.DayOfMonth != nil:
			s += fmt.Sprintf(" day=%d", *p.DayOfMonth)
		}
	}
	return s
}

func (r rule) view() ruleView {
	v := ruleView{
		TaskID: r.ID, Title: r.Title, Time: timeRange(r.StartTimeMinutes, r.EstimatedDurationMinutes),
		Repeat: r.repeatText(), Pomodoro: r.RequiresPomodoro, Reschedulable: r.Reschedulable,
		Priority: r.Priority, Active: r.IsActive,
	}
	if r.EffortMinutes != nil {
		v.EffortMinutes = *r.EffortMinutes
	}
	if r.RecurrenceKind == "once" {
		v.Date = r.StartDate
	}
	if r.Due != nil {
		v.Due = *r.Due
	}
	if r.Topic != nil {
		v.Topic = r.Topic.Name
	}
	return v
}

type occurrence struct {
	ID              string `json:"id"`
	TaskID          string `json:"task_id"`
	Date            string `json:"date"`
	Status          string `json:"status"`
	ProgressMinutes int    `json:"progress_minutes"`
	Task            *rule  `json:"task"`
}

type dayEntry struct {
	OccurrenceID  string `json:"occurrence_id"`
	TaskID        string `json:"task_id"`
	Title         string `json:"title"`
	Time          string `json:"time,omitempty"`
	Status        string `json:"status"`
	EffortMinutes int    `json:"effort_minutes,omitempty"`
	DoneMinutes   int    `json:"done_minutes,omitempty"`
	Pomodoro      bool   `json:"pomodoro"`
	Reschedulable bool   `json:"reschedulable"`
	Repeat        string `json:"repeat,omitempty"`
	Topic         string `json:"topic,omitempty"`
	Note          string `json:"note,omitempty"`
}

func (d dayEntry) sortKey() string {
	if d.Time == "" {
		return "99:99 " + d.Title
	}
	return d.Time + " " + d.Title
}

func (o occurrence) entry() dayEntry {
	e := dayEntry{OccurrenceID: o.ID, TaskID: o.TaskID, Status: o.Status, DoneMinutes: o.ProgressMinutes}
	if r := o.Task; r != nil {
		v := r.view()
		e.Title, e.Time, e.EffortMinutes, e.Pomodoro, e.Reschedulable, e.Repeat, e.Topic =
			v.Title, v.Time, v.EffortMinutes, v.Pomodoro, v.Reschedulable, v.Repeat, v.Topic
	}
	return e
}

func (t *tasksAPI) tasks(ctx context.Context) ([]rule, error) {
	raw, err := t.c.do(ctx, http.MethodGet, "/api/v1/tasks", nil)
	if err != nil {
		return nil, err
	}
	var list []rule
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse tasks: %w", err)
	}
	return list, nil
}

func (t *tasksAPI) occurrences(ctx context.Context, date, taskID string) ([]occurrence, error) {
	q := url.Values{}
	q.Set("from", date)
	q.Set("to", date)
	if taskID != "" {
		q.Set("task_id", taskID)
	}
	raw, err := t.c.do(ctx, http.MethodGet, "/api/v1/occurrences?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var list []occurrence
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse occurrences: %w", err)
	}
	return withoutReplaced(list), nil
}

// resolve finds a task by id or by title: an exact title first, then a unique part of a title, active tasks first.
func (t *tasksAPI) resolve(ctx context.Context, ref string) (rule, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return rule{}, fmt.Errorf("укажи задачу: название или id (task)")
	}
	all, err := t.tasks(ctx)
	if err != nil {
		return rule{}, err
	}
	if _, err := uuid.Parse(ref); err == nil {
		for _, r := range all {
			if r.ID == ref {
				return r, nil
			}
		}
		return rule{}, fmt.Errorf("задачи с id %s нет", ref)
	}
	found, err := pickRule(originals(all), ref)
	if err != nil {
		if changed, other := pickRule(all, ref); other == nil {
			return changed, nil
		}
	}
	return found, err
}

func pickRule(all []rule, ref string) (rule, error) {
	q := strings.ToLower(ref)
	var exact, partial []rule
	for _, r := range all {
		title := strings.ToLower(r.Title)
		switch {
		case title == q:
			exact = append(exact, r)
		case strings.Contains(title, q) || (len([]rune(title)) >= 4 && strings.Contains(q, title)):
			partial = append(partial, r)
		}
	}
	for _, group := range [][]rule{exact, partial} {
		active := group[:0:0]
		for _, r := range group {
			if r.IsActive {
				active = append(active, r)
			}
		}
		if len(active) == 1 {
			return active[0], nil
		}
		if len(active) > 1 {
			return rule{}, ambiguous(ref, active)
		}
		if len(group) == 1 {
			return group[0], nil
		}
		if len(group) > 1 {
			return rule{}, ambiguous(ref, group)
		}
	}
	return rule{}, fmt.Errorf("задачу «%s» не нашёл; посмотри названия через tasks_find", ref)
}

func ambiguous(ref string, rules []rule) error {
	var names []string
	for i, r := range rules {
		if i == 5 {
			break
		}
		names = append(names, fmt.Sprintf("«%s» (%s)", r.Title, r.ID))
	}
	return fmt.Errorf("под «%s» подходит несколько задач: %s; передай id нужной", ref, strings.Join(names, ", "))
}

func (t *tasksAPI) findOccurrence(ctx context.Context, occurrenceID, ref, day string) (occurrence, error) {
	date, err := t.date(day)
	if err != nil {
		return occurrence{}, err
	}
	if occurrenceID != "" {
		if _, err := uuid.Parse(occurrenceID); err != nil {
			return occurrence{}, fmt.Errorf("occurrence_id должен быть id вхождения")
		}
		occs, err := t.occurrences(ctx, date, "")
		if err != nil {
			return occurrence{}, err
		}
		for _, o := range occs {
			if o.ID == occurrenceID {
				return o, nil
			}
		}
		return occurrence{ID: occurrenceID}, nil
	}
	if strings.TrimSpace(ref) == "" {
		return occurrence{}, fmt.Errorf("укажи задачу (task) или occurrence_id")
	}
	occs, err := t.occurrences(ctx, date, "")
	if err != nil {
		return occurrence{}, err
	}
	var rules []rule
	byTask := map[string]occurrence{}
	for _, o := range occs {
		if o.ID == ref {
			return o, nil
		}
		if o.Task == nil {
			continue
		}
		r := *o.Task
		r.ID = o.TaskID
		if r.ID == ref || r.copies(ref) {
			return o, nil
		}
		rules = append(rules, r)
		byTask[r.ID] = o
	}
	r, err := pickRule(rules, ref)
	if err != nil {
		return occurrence{}, fmt.Errorf("на %s: %w", date, err)
	}
	return byTask[r.ID], nil
}

func (t *tasksAPI) topicList(ctx context.Context) ([]topic, error) {
	raw, err := t.c.do(ctx, http.MethodGet, "/api/v1/topics", nil)
	if err != nil {
		return nil, err
	}
	var list []topic
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse topics: %w", err)
	}
	return list, nil
}

func (t *tasksAPI) resolveTopic(ctx context.Context, ref string) (topic, error) {
	list, err := t.topicList(ctx)
	if err != nil {
		return topic{}, err
	}
	q := strings.ToLower(strings.TrimSpace(ref))
	var partial []topic
	for _, tp := range list {
		if tp.ID == ref || strings.ToLower(tp.Name) == q {
			return tp, nil
		}
		if strings.Contains(strings.ToLower(tp.Name), q) {
			partial = append(partial, tp)
		}
	}
	if len(partial) == 1 {
		return partial[0], nil
	}
	var names []string
	for _, tp := range list {
		if !tp.IsArchived {
			names = append(names, tp.Name)
		}
	}
	return topic{}, fmt.Errorf("темы «%s» нет; есть: %s (новую создаёт tasks_topics action=create)", ref, strings.Join(names, ", "))
}

func (t *tasksAPI) topicsAction(ctx context.Context, action, ref, name, parent string) (string, error) {
	list, err := t.topicList(ctx)
	if err != nil {
		return "", err
	}
	names := map[string]string{}
	for _, tp := range list {
		names[tp.ID] = tp.Name
	}
	parentID := func() (any, error) {
		if strings.TrimSpace(parent) == "" || isNone(parent) {
			return nil, nil
		}
		p, err := t.resolveTopic(ctx, parent)
		if err != nil {
			return nil, err
		}
		return p.ID, nil
	}
	switch action {
	case "list":
		type view struct {
			ID, Name, Parent string
			Archived         bool `json:",omitempty"`
		}
		out := []view{}
		for _, tp := range list {
			v := view{ID: tp.ID, Name: tp.Name, Archived: tp.IsArchived}
			if tp.ParentID != nil {
				v.Parent = names[*tp.ParentID]
			}
			out = append(out, v)
		}
		return MustJSON(out), nil
	case "create":
		if strings.TrimSpace(name) == "" {
			return "", fmt.Errorf("нужно name")
		}
		pid, err := parentID()
		if err != nil {
			return "", err
		}
		raw, err := t.c.do(ctx, http.MethodPost, "/api/v1/topics", map[string]any{"name": name, "parent_id": pid})
		return string(raw), err
	case "rename", "move", "archive", "delete":
		tp, err := t.resolveTopic(ctx, ref)
		if err != nil {
			return "", err
		}
		if action == "delete" {
			raw, err := t.c.do(ctx, http.MethodDelete, "/api/v1/topics/"+tp.ID, nil)
			if err != nil {
				return "", err
			}
			_ = raw
			return MustJSON(map[string]any{"status": "удалена", "topic": tp.Name}), nil
		}
		current, err := t.c.getObject(ctx, "/api/v1/topics/"+tp.ID)
		if err != nil {
			return "", err
		}
		body := pick(current, []string{"name", "parent_id", "description", "is_archived"})
		switch action {
		case "rename":
			if strings.TrimSpace(name) == "" {
				return "", fmt.Errorf("нужно новое name")
			}
			body["name"] = name
		case "move":
			pid, err := parentID()
			if err != nil {
				return "", err
			}
			body["parent_id"] = pid
		case "archive":
			body["is_archived"] = true
		}
		raw, err := t.c.do(ctx, http.MethodPut, "/api/v1/topics/"+tp.ID, body)
		return string(raw), err
	}
	return "", fmt.Errorf("action: list, create, rename, move, archive или delete")
}
