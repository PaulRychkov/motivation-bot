package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// pomodoroSettingsView is what the agent sees of the timer settings: the overlay and the activity tracker
// (which may hold an API key) stay out of the dialog.
var pomodoroSettingsView = []string{
	"focus_duration_seconds", "short_break_seconds", "long_break_seconds", "day_blocks", "day_start_minutes",
	"day_end_minutes", "window_share_percent", "auto_start_break", "auto_start_focus", "sound_enabled",
}

// NewPomodoroTools gives the agent the timer controls and settings the pomodoro MCP server lacks: pause and
// resume, starting a given plan slot, breaks, durations and auto-start, relabelling sessions and day presets.
// They call the pomodoro REST API of the same app the MCP tools reach.
func NewPomodoroTools(base string) *Static {
	c := newRestClient("pomodoro", base)
	s := NewStatic()

	state := func(ctx context.Context, method, path string, body any) (string, error) {
		raw, err := c.do(ctx, method, path, body)
		if err != nil {
			return "", err
		}
		return compactState(raw), nil
	}

	s.Add("pomodoro_get_state",
		"Состояние таймера помидора: фаза (idle/focus/short_break/long_break), пауза, остаток, к чему привязан, пройдено слотов и засчитано за день.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return state(ctx, http.MethodGet, "/api/v1/state", nil)
		})

	s.Add("pomodoro_pause", "Поставить идущий помидор или перерыв на паузу.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return state(ctx, http.MethodPost, "/api/v1/rpc/pause", map[string]any{})
		})

	s.Add("pomodoro_resume", "Продолжить помидор или перерыв после паузы.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return state(ctx, http.MethodPost, "/api/v1/rpc/resume", map[string]any{})
		})

	s.Add("pomodoro_start_slot",
		"Запустить конкретный слот плана помидоров по idx (из раздела «Сегодня» или pomodoro_get_day_plan). Идущий фокус паркуется и продолжится позже.",
		obj(map[string]any{"idx": prop("integer", "индекс слота плана")}, "idx"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Idx *int `json:"idx"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Idx == nil {
				return "", fmt.Errorf("нужен idx слота")
			}
			return state(ctx, http.MethodPost, "/api/v1/rpc/start-slot", map[string]any{"idx": *in.Idx})
		})

	s.Add("pomodoro_start_next",
		"Начать следующую сессию по плану (после перерыва — фокус, после фокуса — перерыв). Можно привязать метку или задачу tasks.",
		obj(map[string]any{
			"label":      prop("string", "свободная метка вместо задачи"),
			"task_id":    prop("string", "UUID задачи из tasks"),
			"task_title": prop("string", "название задачи для отображения"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			body, err := bindingBody(args)
			if err != nil {
				return "", err
			}
			return state(ctx, http.MethodPost, "/api/v1/rpc/start-next", body)
		})

	s.Add("pomodoro_start_break", "Начать перерыв сейчас.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return state(ctx, http.MethodPost, "/api/v1/rpc/start-break", map[string]any{})
		})

	s.Add("pomodoro_skip_break", "Пропустить положенный перерыв и перейти к следующему помидору.", nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return state(ctx, http.MethodPost, "/api/v1/rpc/skip-break", map[string]any{})
		})

	s.Add("pomodoro_get_settings",
		"Настройки таймера: длительности фокуса и перерывов (секунды), блоки дня (ритм длинных перерывов), начало и конец активного дня (минуты от полуночи), доля помидоров окна его задаче, автостарт перерыва и фокуса, звук.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			current, err := c.getObject(ctx, "/api/v1/settings")
			if err != nil {
				return "", err
			}
			return MustJSON(pick(current, pomodoroSettingsView)), nil
		})

	s.Add("pomodoro_update_settings",
		"Изменить настройки таймера. Передавай только меняемые поля, остальное сохранится. План дня после этого пересобирается сам. Длину одного конкретного помидора меняй через pomodoro_set_plan_slot, а не здесь.",
		obj(map[string]any{
			"focus_minutes":        prop("integer", "длина фокуса по умолчанию, минуты (обычно 25)"),
			"short_break_minutes":  prop("integer", "короткий перерыв, минуты"),
			"long_break_minutes":   prop("integer", "длинный перерыв, минуты"),
			"day_blocks":           map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "помидоров в блоке до длинного перерыва, например [4,4]"},
			"day_start_minutes":    prop("integer", "начало активного дня, минуты от полуночи (06:00 = 360)"),
			"day_end_minutes":      prop("integer", "конец активного дня, минуты от полуночи (20:00 = 1200)"),
			"window_share_percent": prop("integer", "0..100 — доля помидоров рабочего окна, отданная его задаче"),
			"auto_start_break":     prop("boolean", "перерыв стартует сам после фокуса"),
			"auto_start_focus":     prop("boolean", "фокус стартует сам после перерыва"),
			"sound_enabled":        prop("boolean", "звук окончания"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			patch, err := settingsPatch(args)
			if err != nil {
				return "", err
			}
			if len(patch) == 0 {
				return "", fmt.Errorf("нечего менять: передай хотя бы одно поле")
			}
			current, err := c.getObject(ctx, "/api/v1/settings")
			if err != nil {
				return "", err
			}
			for k, v := range patch {
				current[k] = v
			}
			raw, err := c.do(ctx, http.MethodPut, "/api/v1/settings", current)
			if err != nil {
				return "", err
			}
			var saved map[string]any
			if json.Unmarshal(raw, &saved) != nil {
				return `{"status":"ok"}`, nil
			}
			return MustJSON(pick(saved, pomodoroSettingsView)), nil
		})

	s.Add("pomodoro_list_sessions",
		"Сессии помидора (фокусы и перерывы) за период с id, временем, исходом, засчитанной долей и привязкой. По умолчанию — сегодня.",
		obj(map[string]any{
			"from": prop("string", "YYYY-MM-DD или RFC3339, по умолчанию начало сегодняшнего дня"),
			"to":   prop("string", "YYYY-MM-DD или RFC3339, по умолчанию конец сегодняшнего дня"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ From, To string }
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			q := url.Values{}
			if in.From != "" {
				q.Set("from", in.From)
			}
			if in.To != "" {
				q.Set("to", in.To)
			}
			path := "/api/v1/sessions"
			if len(q) > 0 {
				path += "?" + q.Encode()
			}
			raw, err := c.do(ctx, http.MethodGet, path, nil)
			return string(raw), err
		})

	s.Add("pomodoro_relabel_session",
		"Перепривязать сессию (в том числе завершённую сегодня) к другой задаче или метке — прогресс уйдёт в нужную задачу.",
		obj(map[string]any{
			"session_id": prop("string", "UUID сессии из pomodoro_list_sessions"),
			"label":      prop("string", "свободная метка вместо задачи"),
			"task_id":    prop("string", "UUID задачи из tasks"),
			"task_title": prop("string", "название задачи для отображения"),
		}, "session_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			id, err := uuidArg(args, "session_id")
			if err != nil {
				return "", err
			}
			body, err := bindingBody(args)
			if err != nil {
				return "", err
			}
			if len(body) == 0 {
				return "", fmt.Errorf("нужна label или task_id")
			}
			raw, err := c.do(ctx, http.MethodPatch, "/api/v1/sessions/"+id, body)
			return string(raw), err
		})

	s.Add("pomodoro_list_presets",
		"Пресеты дня (сохранённые раскладки помидоров) и какие дни недели за ними закреплены.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			presets, err := c.do(ctx, http.MethodGet, "/api/v1/rpc/presets", nil)
			if err != nil {
				return "", err
			}
			schedule, err := c.do(ctx, http.MethodGet, "/api/v1/rpc/preset-schedule", nil)
			if err != nil {
				return "", err
			}
			return MustJSON(map[string]json.RawMessage{"presets": presets, "schedule": schedule}), nil
		})

	s.Add("pomodoro_save_preset",
		"Сохранить текущий план помидоров (число слотов и их длины) как пресет под именем.",
		obj(map[string]any{"name": prop("string", "имя пресета")}, "name"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Name string }
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Name) == "" {
				return "", fmt.Errorf("нужно имя пресета")
			}
			raw, err := c.do(ctx, http.MethodPost, "/api/v1/rpc/presets", map[string]any{"name": in.Name})
			return string(raw), err
		})

	s.Add("pomodoro_delete_preset",
		"Удалить пресет дня по имени. Только по прямой просьбе.",
		obj(map[string]any{"name": prop("string", "имя пресета")}, "name"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct{ Name string }
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if strings.TrimSpace(in.Name) == "" {
				return "", fmt.Errorf("нужно имя пресета")
			}
			raw, err := c.do(ctx, http.MethodDelete, "/api/v1/rpc/presets/"+url.PathEscape(in.Name), nil)
			return string(raw), err
		})

	s.Add("pomodoro_assign_preset",
		"Закрепить пресет за днём недели (1 = понедельник … 7 = воскресенье); пустое имя снимает пресет с этого дня.",
		obj(map[string]any{
			"weekday":     prop("integer", "1..7"),
			"preset_name": prop("string", "имя пресета или пусто"),
		}, "weekday"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Weekday    int    `json:"weekday"`
				PresetName string `json:"preset_name"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Weekday < 1 || in.Weekday > 7 {
				return "", fmt.Errorf("weekday должен быть 1..7")
			}
			raw, err := c.do(ctx, http.MethodPut, "/api/v1/rpc/preset-schedule", map[string]any{"weekday": in.Weekday, "preset_name": in.PresetName})
			return string(raw), err
		})

	return s
}

func bindingBody(args json.RawMessage) (map[string]any, error) {
	var in struct {
		Label     string `json:"label"`
		TaskID    string `json:"task_id"`
		TaskTitle string `json:"task_title"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	body := map[string]any{}
	switch {
	case in.TaskID != "":
		if _, err := uuid.Parse(in.TaskID); err != nil {
			return nil, fmt.Errorf("task_id должен быть UUID")
		}
		body["task"] = map[string]any{"source": "tasks", "external_id": in.TaskID, "title_snapshot": in.TaskTitle}
	case strings.TrimSpace(in.Label) != "":
		body["label"] = in.Label
	}
	return body, nil
}

// settingsPatch turns the agent's minutes into the seconds the pomodoro settings keep.
func settingsPatch(args json.RawMessage) (map[string]any, error) {
	patch, err := patchArgs(args, []string{
		"focus_minutes", "short_break_minutes", "long_break_minutes", "day_blocks", "day_start_minutes",
		"day_end_minutes", "window_share_percent", "auto_start_break", "auto_start_focus", "sound_enabled",
	})
	if err != nil {
		return nil, err
	}
	seconds := map[string]string{
		"focus_minutes":       "focus_duration_seconds",
		"short_break_minutes": "short_break_seconds",
		"long_break_minutes":  "long_break_seconds",
	}
	out := map[string]any{}
	for k, v := range patch {
		target, ok := seconds[k]
		if !ok {
			out[k] = v
			continue
		}
		minutes, ok := v.(float64)
		if !ok || minutes <= 0 {
			return nil, fmt.Errorf("%s должно быть положительным числом минут", k)
		}
		out[target] = int(minutes * 60)
	}
	return out, nil
}

func pick(m map[string]any, keys []string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

var stateView = []string{
	"phase", "next_phase", "paused", "session_id", "started_at", "planned_seconds", "remaining_seconds", "label",
	"task", "next_planned_seconds", "completed_today", "credit_today", "day_total", "day_complete",
}

func compactState(raw json.RawMessage) string {
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		return string(raw)
	}
	if inner, ok := st["state"].(map[string]any); ok {
		st = inner
	}
	return MustJSON(pick(st, stateView))
}
