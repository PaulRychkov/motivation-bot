package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/google/uuid"
)

// taskFields are the fields of a task rule in the tasks REST API (PUT /api/v1/tasks/{id} replaces all of them).
var taskFields = []string{
	"title", "description", "topic_id", "recurrence_kind", "recurrence_params", "start_date", "due",
	"start_time_minutes", "estimated_duration_minutes", "effort_minutes", "all_day", "requires_pomodoro",
	"activity_kind", "confirm_start", "measured_by", "reschedulable", "priority", "is_active",
}

var taskInputKeys = append([]string{"source", "external_id", "progress"}, taskFields...)

var topicFields = []string{"name", "parent_id", "description", "is_archived"}

// NewTasksTools gives the agent what the tasks MCP server lacks: reading the whole day with ids, editing and
// deleting task rules, and editing the topic tree. They call the tasks REST API directly.
func NewTasksTools(base string, today func() string) *Static {
	c := newRestClient("tasks", base)
	s := NewStatic()

	s.Add("tasks_list_occurrences",
		"Вхождения задач за дни со всеми статусами (pending, completed, skipped, missed, rescheduled) и с id: occurrence_id для tasks_complete_occurrence / tasks_skip_occurrence / tasks_log_progress, task_id для tasks_get_task / tasks_update_task. По умолчанию — сегодня.",
		obj(map[string]any{
			"from":    prop("string", "YYYY-MM-DD, по умолчанию сегодня"),
			"to":      prop("string", "YYYY-MM-DD, по умолчанию = from"),
			"status":  map[string]any{"type": "string", "enum": []string{"pending", "completed", "skipped", "missed", "rescheduled"}},
			"task_id": prop("string", "UUID задачи — только её вхождения"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				From, To, Status string
				TaskID           string `json:"task_id"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.From == "" {
				in.From = today()
			}
			if in.To == "" {
				in.To = in.From
			}
			q := url.Values{}
			q.Set("from", in.From)
			q.Set("to", in.To)
			if in.Status != "" {
				q.Set("status", in.Status)
			}
			if in.TaskID != "" {
				q.Set("task_id", in.TaskID)
			}
			raw, err := c.do(ctx, http.MethodGet, "/api/v1/occurrences?"+q.Encode(), nil)
			if err != nil {
				return "", err
			}
			return compactOccurrences(raw)
		})

	s.Add("tasks_get_task",
		"Полное правило задачи по task_id: тема, повторение, время или объём, приоритет, флаги.",
		obj(map[string]any{"task_id": prop("string", "UUID задачи")}, "task_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "task_id")
			if err != nil {
				return "", err
			}
			raw, err := c.do(ctx, http.MethodGet, "/api/v1/tasks/"+id, nil)
			return string(raw), err
		})

	s.Add("tasks_update_task",
		"Изменить правило задачи (название, тема, повторение, время события, объём, приоритет, переносимость, вкл/выкл). Передавай только меняемые поля; null очищает поле. Остальное сохраняется как было. Вхождения пересоздаются сами. Время события и объём взаимоисключающие: задав effort_minutes, ты уберёшь фиксированное время, и наоборот.",
		obj(map[string]any{
			"task_id":                    prop("string", "UUID задачи"),
			"title":                      prop("string", ""),
			"description":                prop([]string{"string", "null"}, ""),
			"topic_id":                   prop([]string{"string", "null"}, "UUID темы из tasks_list_topics"),
			"recurrence_kind":            map[string]any{"type": "string", "enum": []string{"once", "daily", "weekdays", "weekends", "days_of_week", "every_n_days", "every_n_weeks", "monthly", "spaced_repetition"}},
			"recurrence_params":          prop([]string{"object", "null"}, "days: дни недели 1..7 для days_of_week; n: шаг для every_n_*; day_of_month для monthly; intervals: дни для spaced_repetition"),
			"start_date":                 prop("string", "YYYY-MM-DD, с какого дня действует правило"),
			"due":                        prop([]string{"string", "null"}, "дедлайн YYYY-MM-DD, только для once"),
			"start_time_minutes":         prop([]string{"integer", "null"}, "фиксированное время начала события, минуты от полуночи (07:30 = 450)"),
			"estimated_duration_minutes": prop([]string{"integer", "null"}, "длительность события в минутах"),
			"effort_minutes":             prop([]string{"integer", "null"}, "объём работы в минутах для задачи без времени (делается помидорами)"),
			"all_day":                    prop("boolean", ""),
			"requires_pomodoro":          prop("boolean", "false — событие без помидоров (зал, дорога, встреча)"),
			"activity_kind":              map[string]any{"type": "string", "enum": []string{"useful", "unplanned", "rest"}, "description": "как считать время задачи в отчёте дня"},
			"confirm_start":              prop("boolean", "только для событий со временем: бот спрашивает, началось ли событие"),
			"measured_by":                map[string]any{"type": "string", "enum": []string{"", "workout"}, "description": "workout — фактическое время берётся из тренировок браслета"},
			"reschedulable":              prop("boolean", "можно ли переносить пропущенные вхождения"),
			"priority":                   prop("integer", "1..5, 1 — высший; влияет на долю помидоров в плане"),
			"is_active":                  prop("boolean", "false — выключить задачу, не удаляя"),
		}, "task_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "task_id")
			if err != nil {
				return "", err
			}
			patch, err := patchArgs(args, taskFields)
			if err != nil {
				return "", err
			}
			if len(patch) == 0 {
				return "", fmt.Errorf("нечего менять: передай хотя бы одно поле")
			}
			current, err := c.getObject(ctx, "/api/v1/tasks/"+id)
			if err != nil {
				return "", err
			}
			body := MergeTaskPatch(current, patch)
			raw, err := c.do(ctx, http.MethodPut, "/api/v1/tasks/"+id, body)
			return string(raw), err
		})

	s.Add("tasks_delete_task",
		"Удалить задачу целиком со всеми вхождениями. Необратимо — только по прямой просьбе пользователя; чтобы просто убрать задачу из дней, лучше tasks_update_task с is_active=false.",
		obj(map[string]any{"task_id": prop("string", "UUID задачи")}, "task_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "task_id")
			if err != nil {
				return "", err
			}
			raw, err := c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+id, nil)
			return string(raw), err
		})

	s.Add("tasks_update_topic",
		"Изменить тему дерева задач: переименовать, перенести под другого родителя (parent_id, null — в корень), описание, архив. Передавай только меняемые поля.",
		obj(map[string]any{
			"topic_id":    prop("string", "UUID темы из tasks_list_topics"),
			"name":        prop("string", ""),
			"parent_id":   prop([]string{"string", "null"}, "UUID родительской темы"),
			"description": prop([]string{"string", "null"}, ""),
			"is_archived": prop("boolean", ""),
		}, "topic_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "topic_id")
			if err != nil {
				return "", err
			}
			patch, err := patchArgs(args, topicFields)
			if err != nil {
				return "", err
			}
			current, err := c.getObject(ctx, "/api/v1/topics/"+id)
			if err != nil {
				return "", err
			}
			body := map[string]any{}
			for _, k := range topicFields {
				if v, ok := current[k]; ok {
					body[k] = v
				}
			}
			for k, v := range patch {
				body[k] = v
			}
			raw, err := c.do(ctx, http.MethodPut, "/api/v1/topics/"+id, body)
			return string(raw), err
		})

	s.Add("tasks_delete_topic",
		"Удалить тему из дерева задач. Только по прямой просьбе; чтобы скрыть тему, лучше tasks_update_topic с is_archived=true.",
		obj(map[string]any{"topic_id": prop("string", "UUID темы")}, "topic_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "topic_id")
			if err != nil {
				return "", err
			}
			raw, err := c.do(ctx, http.MethodDelete, "/api/v1/topics/"+id, nil)
			return string(raw), err
		})

	return s
}

// MergeTaskPatch builds the full PUT body of a task from its current state and a patch. A fixed start time and an
// effort budget exclude each other, so setting one clears the other unless the patch sets both explicitly.
func MergeTaskPatch(current, patch map[string]any) map[string]any {
	body := map[string]any{}
	for _, k := range taskInputKeys {
		if v, ok := current[k]; ok {
			body[k] = v
		}
	}
	_, setsTime := patch["start_time_minutes"]
	_, setsDuration := patch["estimated_duration_minutes"]
	if v, ok := patch["effort_minutes"]; ok && v != nil && !setsTime {
		body["start_time_minutes"] = nil
		if !setsDuration {
			body["estimated_duration_minutes"] = nil
		}
	}
	if v, ok := patch["start_time_minutes"]; ok && v != nil {
		if _, setsEffort := patch["effort_minutes"]; !setsEffort {
			body["effort_minutes"] = nil
		}
	}
	for k, v := range patch {
		body[k] = v
	}
	return body
}

type dayOccurrence struct {
	OccurrenceID     string `json:"occurrence_id"`
	TaskID           string `json:"task_id"`
	Date             string `json:"date"`
	Title            string `json:"title"`
	Status           string `json:"status"`
	ProgressMinutes  int    `json:"progress_minutes"`
	EffortMinutes    *int   `json:"effort_minutes,omitempty"`
	StartTimeMinutes *int   `json:"start_time_minutes,omitempty"`
	DurationMinutes  *int   `json:"estimated_duration_minutes,omitempty"`
	RequiresPomodoro bool   `json:"requires_pomodoro"`
	Reschedulable    bool   `json:"reschedulable"`
	Recurrence       string `json:"recurrence_kind,omitempty"`
	Priority         int    `json:"priority,omitempty"`
	Topic            string `json:"topic,omitempty"`
}

func compactOccurrences(raw json.RawMessage) (string, error) {
	var list []struct {
		ID              string `json:"id"`
		TaskID          string `json:"task_id"`
		Date            string `json:"date"`
		Status          string `json:"status"`
		ProgressMinutes int    `json:"progress_minutes"`
		Task            *struct {
			Title                    string `json:"title"`
			EffortMinutes            *int   `json:"effort_minutes"`
			StartTimeMinutes         *int   `json:"start_time_minutes"`
			EstimatedDurationMinutes *int   `json:"estimated_duration_minutes"`
			RequiresPomodoro         bool   `json:"requires_pomodoro"`
			Reschedulable            bool   `json:"reschedulable"`
			RecurrenceKind           string `json:"recurrence_kind"`
			Priority                 int    `json:"priority"`
			Topic                    *struct {
				Name string `json:"name"`
			} `json:"topic"`
		} `json:"task"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return string(raw), nil
	}
	out := make([]dayOccurrence, 0, len(list))
	for _, o := range list {
		d := dayOccurrence{OccurrenceID: o.ID, TaskID: o.TaskID, Date: o.Date, Status: o.Status, ProgressMinutes: o.ProgressMinutes}
		if t := o.Task; t != nil {
			d.Title = t.Title
			d.EffortMinutes = t.EffortMinutes
			d.StartTimeMinutes = t.StartTimeMinutes
			d.DurationMinutes = t.EstimatedDurationMinutes
			d.RequiresPomodoro = t.RequiresPomodoro
			d.Reschedulable = t.Reschedulable
			d.Recurrence = t.RecurrenceKind
			d.Priority = t.Priority
			if t.Topic != nil {
				d.Topic = t.Topic.Name
			}
		}
		out = append(out, d)
	}
	return MustJSON(out), nil
}

func uuidArg(args json.RawMessage, key string) (string, error) {
	var in map[string]any
	if err := decodeArgs(args, &in); err != nil {
		return "", err
	}
	s, _ := in[key].(string)
	if _, err := uuid.Parse(s); err != nil {
		return "", fmt.Errorf("%s должен быть UUID", key)
	}
	return s, nil
}
