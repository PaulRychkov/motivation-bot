package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// pomodoroSettingsView is what the agent sees of the timer settings: the overlay and the activity tracker
// (which may hold an API key) stay out of the dialog.
var pomodoroSettingsView = []string{
	"focus_duration_seconds", "short_break_seconds", "long_break_seconds", "day_blocks", "day_start_minutes",
	"day_end_minutes", "window_share_percent", "auto_start_break", "auto_start_focus", "sound_enabled",
}

// TaskRef resolves a task the user named (a title or an id) to its id and title.
type TaskRef func(ctx context.Context, ref string) (id, title string, err error)

// TaskResolver gives the pomodoro tools the tasks lookup of the same dialog.
func TaskResolver(base string, now Clock) TaskRef {
	t := &tasksAPI{c: newRestClient("tasks", base), now: now}
	return func(ctx context.Context, ref string) (string, string, error) {
		r, err := t.resolve(ctx, ref)
		if err != nil {
			return "", "", err
		}
		r, err = t.todays(ctx, r)
		return r.ID, r.Title, err
	}
}

// NewPomodoroTools is the pomodoro timer as the dialog sees it: state, start/pause/stop, the day plan, settings,
// sessions and presets, on top of the REST API of the pomodoro app.
func NewPomodoroTools(base string, tasks TaskRef, now Clock, heard ...string) *Static {
	p := &pomodoroAPI{c: newRestClient("pomodoro", base), tasks: tasks, now: now}
	s := NewStatic()

	s.Add("pomodoro_status",
		"Что сейчас с таймером помидора: фаза (idle — ничего не идёт, focus — помидор, short_break/long_break — перерыв), пауза, сколько осталось, на какую задачу, сколько помидоров сделано и засчитано сегодня.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			return p.state(ctx, http.MethodGet, "/api/v1/rpc/state", nil)
		})

	start := map[string]any{
		"task":  prop("string", "название задачи или её id"),
		"label": prop("string", "свободная метка, если это не задача"),
		"slot":  prop("integer", "номер слота плана (с 1, как в плане)"),
	}
	var consent []string
	if len(heard) > 0 {
		start["asked"] = prop("string", "его слова, которыми он просит запустить или соглашается на твоё предложение, дословно")
		consent = []string{"asked"}
	}

	s.Add("pomodoro_start",
		"Запустить помидор — только когда он сам просит или соглашается на твоё предложение. Рассказ о том, что не получается или не хочется, — не просьба: сначала предложи и дождись согласия. Без task, label и slot — следующий слот плана дня. task — на задачу (название или id), label — на дело вне задач («почта»), slot — слот плана по номеру.",
		obj(start, consent...),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Task  string `json:"task"`
				Label string `json:"label"`
				Slot  *int   `json:"slot"`
				Asked string `json:"asked"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if len(heard) > 0 && !quoted(in.Asked, heard) {
				return "", fmt.Errorf("помидор не запущен: в его сообщениях нет слов «%s». Запускай только по его просьбе или согласию: если их нет, предложи и спроси", in.Asked)
			}
			if in.Slot != nil {
				if *in.Slot < 1 {
					return "", fmt.Errorf("slot — номер слота с 1")
				}
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/start-slot", map[string]any{"idx": *in.Slot - 1})
			}
			if strings.TrimSpace(in.Task) != "" || strings.TrimSpace(in.Label) != "" {
				body, err := p.binding(ctx, in.Task, in.Label)
				if err != nil {
					return "", err
				}
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/start-focus", body)
			}
			if idx, ok := p.nextSlot(ctx); ok {
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/start-slot", map[string]any{"idx": idx})
			}
			return p.state(ctx, http.MethodPost, "/api/v1/rpc/start-next", map[string]any{})
		})

	s.Add("pomodoro_control",
		"Управлять идущим помидором или перерывом: pause — пауза, resume — продолжить, stop — завершить досрочно с зачётом доли по времени, cancel — отменить без зачёта, start_break — начать перерыв, skip_break — пропустить перерыв.",
		obj(map[string]any{
			"action": enumProp([]string{"pause", "resume", "stop", "cancel", "start_break", "skip_break"}, ""),
		}, "action"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action string `json:"action"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			switch in.Action {
			case "pause", "resume", "start_break", "skip_break":
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/"+strings.ReplaceAll(in.Action, "_", "-"), map[string]any{})
			case "stop":
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/stop", map[string]any{"outcome": "completed"})
			case "cancel":
				return p.state(ctx, http.MethodPost, "/api/v1/rpc/stop", map[string]any{"outcome": "abandoned"})
			}
			return "", fmt.Errorf("action: pause, resume, stop, cancel, start_break или skip_break")
		})

	s.Add("pomodoro_plan",
		"План помидоров на сегодня: слоты с номером (slot), временем, задачей, длиной и отметкой, сделан ли. refresh=true заново раскладывает свободные слоты по задачам.",
		obj(map[string]any{"refresh": prop("boolean", "пересобрать план")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Refresh bool `json:"refresh"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			method, path := http.MethodGet, "/api/v1/rpc/day-plan"
			if in.Refresh {
				method, path = http.MethodPost, "/api/v1/rpc/refresh-day-plan"
			}
			raw, err := p.c.do(ctx, method, path, nil)
			if err != nil {
				return "", err
			}
			return compactPlan(raw), nil
		})

	s.Add("pomodoro_set_slot",
		"Изменить слот плана помидоров по номеру: отдать задаче (task) или метке (label), вернуть авто-выбор (clear=true), поменять длину фокуса или перерыва в минутах.",
		obj(map[string]any{
			"slot":          prop("integer", "номер слота (с 1, как в плане)"),
			"task":          prop("string", "название задачи или её id"),
			"label":         prop("string", "метка"),
			"clear":         prop("boolean", "снять ручную привязку"),
			"focus_minutes": prop("integer", "длина фокуса"),
			"break_minutes": prop("integer", "длина перерыва после"),
		}, "slot"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Slot         *int   `json:"slot"`
				Task         string `json:"task"`
				Label        string `json:"label"`
				Clear        bool   `json:"clear"`
				FocusMinutes *int   `json:"focus_minutes"`
				BreakMinutes *int   `json:"break_minutes"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Slot == nil {
				return "", fmt.Errorf("нужен slot — номер слота плана")
			}
			if *in.Slot < 1 {
				return "", fmt.Errorf("slot — номер слота с 1")
			}
			body := map[string]any{"idx": *in.Slot - 1}
			if in.Task != "" || in.Label != "" {
				b, err := p.binding(ctx, in.Task, in.Label)
				if err != nil {
					return "", err
				}
				for k, v := range b {
					body[k] = v
				}
			}
			if in.Clear {
				body["clear_binding"] = true
			}
			if in.FocusMinutes != nil {
				body["focus_minutes"] = *in.FocusMinutes
			}
			if in.BreakMinutes != nil {
				body["break_minutes"] = *in.BreakMinutes
			}
			if len(body) == 1 {
				return "", fmt.Errorf("нечего менять в слоте: task, label, clear, focus_minutes или break_minutes")
			}
			raw, err := p.c.do(ctx, http.MethodPost, "/api/v1/rpc/set-plan-slot", body)
			if err != nil {
				return "", err
			}
			return compactPlan(raw), nil
		})

	s.Add("pomodoro_get_settings",
		"Настройки помидора: длины фокуса и перерывов, блоки помидоров до длинного перерыва, начало и конец активного дня, доля окна под задачу окна, автостарт, звук, размеры оверлея на экране.",
		nil,
		func(ctx context.Context, _ json.RawMessage) (string, error) {
			current, err := p.c.getObject(ctx, "/api/v1/settings")
			if err != nil {
				return "", err
			}
			return MustJSON(p.settingsView(current)), nil
		})

	s.Add("pomodoro_update_settings",
		"Изменить настройки помидора: длины, активный день, автостарт, звук, размер оверлея на экране. Передавай только то, что меняется. План дня пересоберётся сам.",
		obj(map[string]any{
			"focus_minutes":        prop("integer", "длина помидора"),
			"short_break_minutes":  prop("integer", "короткий перерыв"),
			"long_break_minutes":   prop("integer", "длинный перерыв"),
			"day_blocks":           map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "помидоров в блоке до длинного перерыва, по блокам, например [4,4]"},
			"day_start":            prop("string", "начало активного дня HH:MM"),
			"day_end":              prop("string", "конец активного дня HH:MM"),
			"window_share_percent": prop("integer", "сколько процентов помидоров в рабочем окне отдавать самой работе"),
			"auto_start_break":     prop("boolean", "перерыв стартует сам"),
			"auto_start_focus":     prop("boolean", "следующий помидор стартует сам"),
			"sound_enabled":        prop("boolean", "звук"),
			"overlay_size":         prop("integer", "диаметр круга оверлея на экране, 60–600; один шаг — 10, текущий размер в pomodoro_get_settings"),
			"overlay_digits_size":  prop("integer", "размер цифр оверлея, 12–160; один шаг — 2"),
			"overlay_buttons_size": prop("integer", "размер кнопок оверлея, 16–96; один шаг — 2"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			patch, err := settingsPatch(args)
			if err != nil {
				return "", err
			}
			if len(patch) == 0 {
				return "", fmt.Errorf("нечего менять: передай хотя бы одну настройку")
			}
			current, err := p.c.getObject(ctx, "/api/v1/settings")
			if err != nil {
				return "", err
			}
			before := p.settingsView(current)
			for k, v := range patch {
				if k == "overlay" {
					v = over(current[k], v)
				}
				current[k] = v
			}
			raw, err := p.c.do(ctx, http.MethodPut, "/api/v1/settings", current)
			if err != nil {
				return "", err
			}
			var saved map[string]any
			if err := json.Unmarshal(raw, &saved); err != nil {
				return string(raw), nil
			}
			out := map[string]any{"status": "сохранено", "settings": p.settingsView(saved)}
			noteSettingChanges(out, before, p.settingsView(saved))
			return MustJSON(out), nil
		})

	s.Add("pomodoro_sessions",
		"Помидоры за день: сколько засчитано, брошено и прервано, минуты работы (с идущим и стоящим на паузе), на какие дела, каждый с временем и session_id.",
		obj(map[string]any{"date": prop("string", "день, по умолчанию сегодня")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			date, err := ParseDay(in.Date, p.today())
			if err != nil {
				return "", err
			}
			q := url.Values{}
			q.Set("from", date)
			q.Set("to", date)
			raw, err := p.c.do(ctx, http.MethodGet, "/api/v1/sessions?"+q.Encode(), nil)
			if err != nil {
				return "", err
			}
			return sessionsText(raw, p.today()), nil
		})

	s.Add("pomodoro_relabel_session",
		"Перепривязать прошедший или идущий помидор к другой задаче (task) или метке (label). session_id — из pomodoro_sessions.",
		obj(map[string]any{
			"session_id": prop("string", "id сессии"),
			"task":       prop("string", "название задачи или её id"),
			"label":      prop("string", "метка"),
		}, "session_id"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				SessionID string `json:"session_id"`
				Task      string `json:"task"`
				Label     string `json:"label"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if _, err := uuid.Parse(in.SessionID); err != nil {
				return "", fmt.Errorf("session_id должен быть id сессии из pomodoro_sessions")
			}
			body, err := p.binding(ctx, in.Task, in.Label)
			if err != nil {
				return "", err
			}
			if len(body) == 0 {
				return "", fmt.Errorf("укажи task или label")
			}
			raw, err := p.c.do(ctx, http.MethodPatch, "/api/v1/sessions/"+in.SessionID, body)
			if err != nil {
				return "", err
			}
			return sessionsText(raw, p.today()), nil
		})

	s.Add("pomodoro_presets",
		"Пресеты дня (сохранённые раскладки плана): list — список и за какими днями недели закреплены; save — сохранить текущую раскладку под name; delete — удалить; assign — закрепить name за weekday (1 — понедельник … 7 — воскресенье; пустое name снимает).",
		obj(map[string]any{
			"action":  enumProp([]string{"list", "save", "delete", "assign"}, ""),
			"name":    prop("string", "имя пресета"),
			"weekday": prop("integer", "1..7"),
		}, "action"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Action  string `json:"action"`
				Name    string `json:"name"`
				Weekday int    `json:"weekday"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			switch in.Action {
			case "list":
				presets, err := p.c.do(ctx, http.MethodGet, "/api/v1/rpc/presets", nil)
				if err != nil {
					return "", err
				}
				schedule, err := p.c.do(ctx, http.MethodGet, "/api/v1/rpc/preset-schedule", nil)
				if err != nil {
					return "", err
				}
				return MustJSON(map[string]any{"presets": presets, "schedule": schedule}), nil
			case "save":
				if strings.TrimSpace(in.Name) == "" {
					return "", fmt.Errorf("нужно имя пресета")
				}
				raw, err := p.c.do(ctx, http.MethodPost, "/api/v1/rpc/presets", map[string]any{"name": in.Name})
				return string(raw), err
			case "delete":
				if strings.TrimSpace(in.Name) == "" {
					return "", fmt.Errorf("нужно имя пресета")
				}
				raw, err := p.c.do(ctx, http.MethodDelete, "/api/v1/rpc/presets/"+url.PathEscape(in.Name), nil)
				return string(raw), err
			case "assign":
				if in.Weekday < 1 || in.Weekday > 7 {
					return "", fmt.Errorf("weekday должен быть 1..7")
				}
				raw, err := p.c.do(ctx, http.MethodPut, "/api/v1/rpc/preset-schedule", map[string]any{"weekday": in.Weekday, "preset_name": in.Name})
				return string(raw), err
			}
			return "", fmt.Errorf("action: list, save, delete или assign")
		})

	s.Add("pomodoro_activity",
		"Что было за день по трекеру, с итогами по отдельности: работа за ноутбуком, полезное вне плана, отдых и отдельно то, что шло не за ноутбуком (зал, дорога) — это не работа. «Сколько работал» — только первое. Проверяй этим, когда пользователь спорит с напоминанием.",
		obj(map[string]any{"date": prop("string", "день, по умолчанию сегодня")}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Date string `json:"date"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			date, err := ParseDay(in.Date, p.today())
			if err != nil {
				return "", err
			}
			path := "/api/v1/activity/report?date=" + url.QueryEscape(date)
			raw, err := p.c.do(ctx, http.MethodGet, path, nil)
			if err != nil {
				return "", err
			}
			laptop, err := p.c.do(ctx, http.MethodGet, path+"&source=laptop", nil)
			if err != nil {
				laptop = nil
			}
			return activityText(raw, laptop), nil
		})

	return s
}

type pomodoroAPI struct {
	c     *restClient
	tasks TaskRef
	now   Clock
}

func (p *pomodoroAPI) today() time.Time {
	if p.now == nil {
		return time.Now()
	}
	return p.now()
}

func (p *pomodoroAPI) state(ctx context.Context, method, path string, body any) (string, error) {
	raw, err := p.c.do(ctx, method, path, body)
	if err != nil {
		return "", err
	}
	return compactState(raw), nil
}

// binding is the pomodoro body that ties a session or a slot to a task of tasks or to a free label. A task the
// tasks service does not know becomes a label, so "помидор на чтение" works without a task named so.
func (p *pomodoroAPI) binding(ctx context.Context, task, label string) (map[string]any, error) {
	task, label = strings.TrimSpace(task), strings.TrimSpace(label)
	if task != "" && p.tasks != nil {
		id, title, err := p.tasks(ctx, task)
		if err == nil {
			return map[string]any{"task": map[string]any{"source": "tasks", "external_id": id, "title_snapshot": title}}, nil
		}
		if strings.Contains(err.Error(), "несколько") || strings.Contains(err.Error(), "недоступен") {
			return nil, err
		}
		if label == "" {
			label = task
		}
	} else if task != "" && label == "" {
		label = task
	}
	if label == "" {
		return map[string]any{}, nil
	}
	return map[string]any{"label": label}, nil
}

func (p *pomodoroAPI) nextSlot(ctx context.Context) (int, bool) {
	raw, err := p.c.do(ctx, http.MethodGet, "/api/v1/rpc/day-plan", nil)
	if err != nil {
		return 0, false
	}
	var slots []planSlot
	if json.Unmarshal(raw, &slots) != nil {
		return 0, false
	}
	for _, sl := range slots {
		if !sl.Done && !sl.Overflow && (sl.SessionState == "" || sl.SessionState == "paused") {
			return sl.Idx, true
		}
	}
	return 0, false
}

func (p *pomodoroAPI) settingsView(m map[string]any) map[string]any {
	v := pick(m, pomodoroSettingsView)
	for _, k := range []string{"day_start_minutes", "day_end_minutes"} {
		if n, ok := currentInt(v[k]); ok {
			v[strings.TrimSuffix(k, "_minutes")] = clockText(n)
			delete(v, k)
		}
	}
	for _, k := range []string{"focus_duration_seconds", "short_break_seconds", "long_break_seconds"} {
		if n, ok := currentInt(v[k]); ok {
			v[strings.TrimSuffix(strings.TrimSuffix(k, "_seconds"), "_duration")+"_minutes"] = n / 60
			delete(v, k)
		}
	}
	if overlay, ok := m["overlay"].(map[string]any); ok {
		for name, field := range overlaySizes {
			if size, ok := overlay[field]; ok {
				v[name] = size
			}
		}
	}
	return v
}

var overlaySizes = map[string]string{
	"overlay_size":         "size",
	"overlay_digits_size":  "digits_size",
	"overlay_buttons_size": "buttons_size",
}

func over(current, patch any) any {
	out := map[string]any{}
	for _, layer := range []any{current, patch} {
		fields, _ := layer.(map[string]any)
		for k, v := range fields {
			out[k] = v
		}
	}
	return out
}

// settingsPatch turns the agent's minutes and HH:MM into the seconds and minutes the pomodoro settings keep.
func settingsPatch(args json.RawMessage) (map[string]any, error) {
	patch, err := patchArgs(args, []string{
		"focus_minutes", "short_break_minutes", "long_break_minutes", "day_blocks", "day_start", "day_end",
		"window_share_percent", "auto_start_break", "auto_start_focus", "sound_enabled",
		"overlay_size", "overlay_digits_size", "overlay_buttons_size",
	})
	if err != nil {
		return nil, err
	}
	seconds := map[string]string{
		"focus_minutes":       "focus_duration_seconds",
		"short_break_minutes": "short_break_seconds",
		"long_break_minutes":  "long_break_seconds",
	}
	out, overlay := map[string]any{}, map[string]any{}
	for k, v := range patch {
		if field, ok := overlaySizes[k]; ok {
			overlay[field], out["overlay"] = v, overlay
			continue
		}
		if target, ok := seconds[k]; ok {
			minutes, ok := v.(float64)
			if !ok || minutes <= 0 {
				return nil, fmt.Errorf("%s должно быть положительным числом минут", k)
			}
			out[target] = int(minutes * 60)
			continue
		}
		if k == "day_start" || k == "day_end" {
			s, _ := v.(string)
			m, err := ParseClock(s)
			if err != nil {
				return nil, err
			}
			out[k+"_minutes"] = m
			continue
		}
		out[k] = v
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

type stateView struct {
	Phase            string  `json:"phase"`
	NextPhase        string  `json:"next_phase,omitempty"`
	Paused           bool    `json:"paused"`
	SessionID        *string `json:"session_id,omitempty"`
	RemainingMinutes float64 `json:"remaining_minutes"`
	PlannedMinutes   int     `json:"planned_minutes,omitempty"`
	Task             string  `json:"task,omitempty"`
	Label            string  `json:"label,omitempty"`
	CompletedToday   int     `json:"completed_today"`
	CreditToday      float64 `json:"credit_today"`
}

func compactState(raw json.RawMessage) string {
	var st struct {
		Phase            string  `json:"phase"`
		NextPhase        string  `json:"next_phase"`
		Paused           bool    `json:"paused"`
		SessionID        *string `json:"session_id"`
		PlannedSeconds   int     `json:"planned_seconds"`
		RemainingSeconds int     `json:"remaining_seconds"`
		Label            *string `json:"label"`
		Task             *struct {
			Title string `json:"title_snapshot"`
		} `json:"task"`
		CompletedToday int             `json:"completed_today"`
		CreditToday    float64         `json:"credit_today"`
		State          json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return string(raw)
	}
	if len(st.State) > 0 && st.Phase == "" {
		return compactState(st.State)
	}
	v := stateView{
		Phase: st.Phase, NextPhase: st.NextPhase, Paused: st.Paused, SessionID: st.SessionID,
		RemainingMinutes: float64(st.RemainingSeconds/6) / 10, PlannedMinutes: st.PlannedSeconds / 60,
		CompletedToday: st.CompletedToday, CreditToday: st.CreditToday,
	}
	if st.Task != nil {
		v.Task = st.Task.Title
	}
	if st.Label != nil {
		v.Label = *st.Label
	}
	return MustJSON(v)
}

type planSlot struct {
	Idx  int `json:"idx"`
	Task *struct {
		ExternalID string `json:"external_id"`
		Title      string `json:"title_snapshot"`
	} `json:"task"`
	Label        *string `json:"label"`
	FocusMinutes int     `json:"focus_minutes"`
	BreakMinutes int     `json:"break_minutes"`
	StartMinutes *int    `json:"start_minutes"`
	EndMinutes   *int    `json:"end_minutes"`
	WindowTitle  *string `json:"window_title"`
	Pinned       bool    `json:"pinned"`
	Done         bool    `json:"done"`
	Overflow     bool    `json:"overflow"`
	SessionState string  `json:"session_state"`
}

type slotView struct {
	Slot   int    `json:"slot"`
	Time   string `json:"time,omitempty"`
	What   string `json:"what"`
	TaskID string `json:"task_id,omitempty"`
	Focus  int    `json:"focus_minutes"`
	Break  int    `json:"break_minutes"`
	Window string `json:"window,omitempty"`
	State  string `json:"state,omitempty"`
}

func compactPlan(raw json.RawMessage) string {
	var slots []planSlot
	if err := json.Unmarshal(raw, &slots); err != nil {
		return string(raw)
	}
	out := make([]slotView, 0, len(slots))
	for _, sl := range slots {
		v := slotView{Slot: sl.Idx + 1, Focus: sl.FocusMinutes, Break: sl.BreakMinutes, What: "свободный"}
		if sl.StartMinutes != nil {
			v.Time = clockText(*sl.StartMinutes)
			if sl.EndMinutes != nil {
				v.Time += "–" + clockText(*sl.EndMinutes)
			}
		}
		switch {
		case sl.Task != nil:
			v.What, v.TaskID = sl.Task.Title, sl.Task.ExternalID
		case sl.Label != nil && *sl.Label != "":
			v.What = *sl.Label
		}
		if sl.WindowTitle != nil {
			v.Window = *sl.WindowTitle
		}
		var marks []string
		switch {
		case sl.Done:
			marks = append(marks, "сделан")
		case sl.SessionState == "running":
			marks = append(marks, "идёт")
		case sl.SessionState == "paused":
			marks = append(marks, "на паузе")
		case sl.SessionState == "stopped":
			marks = append(marks, "остановлен")
		}
		if sl.Pinned {
			marks = append(marks, "закреплён")
		}
		if sl.Overflow {
			marks = append(marks, "не влез в день")
		}
		v.State = strings.Join(marks, ", ")
		out = append(out, v)
	}
	return MustJSON(out)
}

type pomodoroSession struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Started   time.Time  `json:"started_at"`
	Ended     *time.Time `json:"ended_at"`
	Seconds   *int       `json:"focus_seconds"`
	Planned   int        `json:"planned_duration_seconds"`
	PausedAt  *time.Time `json:"paused_at"`
	Paused    int        `json:"paused_total_seconds"`
	Outcome   *string    `json:"outcome"`
	Label     *string    `json:"label"`
	TaskID    *string    `json:"task_external_id"`
	TaskTitle *string    `json:"task_title_snapshot"`
}

const (
	focusKind   = "focus"
	underWay    = "идёт сейчас"
	withoutTask = "без дела"
)

var outcomeWords = map[string]string{"completed": "засчитан", "abandoned": "брошен", "interrupted": "прерван"}

func sessionsIn(raw json.RawMessage) []pomodoroSession {
	var wrap struct {
		Sessions []pomodoroSession `json:"sessions"`
		Session  *pomodoroSession  `json:"session"`
	}
	if err := json.Unmarshal(raw, &wrap); err == nil && (wrap.Sessions != nil || wrap.Session != nil) {
		if wrap.Session != nil {
			return append(wrap.Sessions, *wrap.Session)
		}
		return wrap.Sessions
	}
	var one pomodoroSession
	if err := json.Unmarshal(raw, &one); err != nil || one.ID == "" {
		return nil
	}
	return []pomodoroSession{one}
}

func (s pomodoroSession) about() string {
	switch {
	case s.TaskTitle != nil && *s.TaskTitle != "":
		return *s.TaskTitle
	case s.Label != nil && *s.Label != "":
		return *s.Label
	}
	return withoutTask
}

func (s pomodoroSession) result() string {
	if s.Outcome == nil {
		return underWay
	}
	return cmp.Or(outcomeWords[*s.Outcome], *s.Outcome)
}

func (s pomodoroSession) running() bool { return s.Ended == nil && s.Outcome == nil }

func (s pomodoroSession) minutes(now time.Time) int {
	switch {
	case s.Seconds != nil:
		return *s.Seconds / 60
	case !s.running():
		return 0
	}
	until := now
	if s.PausedAt != nil {
		until = *s.PausedAt
	}
	worked := int(until.Sub(s.Started).Seconds()) - s.Paused
	return max(0, min(worked, s.Planned)) / 60
}

type tally struct {
	order []string
	count map[string]int
}

func (t *tally) add(word string) {
	if t.count == nil {
		t.count = map[string]int{}
	}
	if t.count[word]++; t.count[word] == 1 {
		t.order = append(t.order, word)
	}
}

func (t *tally) text() string {
	words := make([]string, len(t.order))
	for i, word := range t.order {
		words[i] = fmt.Sprintf("%s — %d", word, t.count[word])
	}
	return strings.Join(words, ", ")
}

func sessionsText(raw json.RawMessage, now time.Time) string {
	loc := now.Location()
	list := sessionsIn(raw)
	if list == nil && !json.Valid(raw) {
		return truncateText(string(raw), 3000)
	}
	slices.SortStableFunc(list, func(a, b pomodoroSession) int { return a.Started.Compare(b.Started) })
	var results, themes tally
	var rows []string
	minutes, breaks, open := 0, 0, ""
	for _, s := range list {
		if s.Kind != focusKind {
			breaks++
			continue
		}
		results.add(s.result())
		themes.add(s.about())
		minutes += s.minutes(now)
		row := fmt.Sprintf("%d. с %s", len(rows)+1, s.Started.In(loc).Format("15:04"))
		if s.Ended != nil {
			row += " до " + s.Ended.In(loc).Format("15:04")
		}
		state := s.result()
		if s.running() && s.PausedAt != nil {
			state = "на паузе с " + s.PausedAt.In(loc).Format("15:04")
		}
		if s.running() {
			open = fmt.Sprintf(" (из них %d мин в незаконченном помидоре, %s)", s.minutes(now), state)
		}
		row += fmt.Sprintf(", работа %d мин, %s, %s, session_id %s", s.minutes(now), s.about(), state, s.ID)
		if s.TaskID != nil {
			row += ", task_id " + *s.TaskID
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return fmt.Sprintf("Помидоров нет, перерывов %d.", breaks)
	}
	return fmt.Sprintf("Помидоров %d (%s), работы %d мин%s. По делам: %s. Перерывов %d.\n%s",
		len(rows), results.text(), minutes, open, themes.text(), breaks, strings.Join(rows, "\n"))
}

type activityReport struct {
	Date   string `json:"date"`
	Totals struct {
		Useful    int `json:"useful_seconds"`
		Unplanned int `json:"unplanned_seconds"`
		Remote    int `json:"remote_seconds"`
		Rest      int `json:"rest_seconds"`
		Idle      int `json:"inactive_screen_seconds"`
		Unknown   int `json:"unknown_seconds"`
	} `json:"totals"`
	Activities []activityLine `json:"activities"`
	Topics     []activityLine `json:"topics"`
	Apps       []activityLine `json:"apps"`
}

type activityLine struct {
	Activity string `json:"activity"`
	Topic    string `json:"topic"`
	App      string `json:"app"`
	Kind     string `json:"kind"`
	Seconds  int    `json:"seconds"`
}

const activitiesListed = 10

var activityKinds = map[string]string{
	"useful": "по плану", "remote": "удалённая работа", "unplanned": "полезное вне плана", "rest": "отдых", "idle": "экран без движения", "unknown": "не определено",
}

func (l activityLine) name() string { return cmp.Or(l.Activity, l.Topic, l.App) }

func awayFromLaptop(all, laptop []activityLine) []activityLine {
	own := map[string]int{}
	for _, l := range laptop {
		own[l.name()+l.Kind] += l.Seconds
	}
	var out []activityLine
	for _, l := range all {
		if l.Seconds -= own[l.name()+l.Kind]; l.Seconds >= 60 {
			out = append(out, l)
		}
	}
	return out
}

func listedActivities(lines []activityLine, tagged bool, kinds ...string) string {
	var words []string
	for _, l := range lines {
		if l.Seconds < 60 || len(kinds) > 0 && !slices.Contains(kinds, l.Kind) || len(words) == activitiesListed {
			continue
		}
		word := fmt.Sprintf("%s %d", l.name(), l.Seconds/60)
		if tagged {
			word += " (" + cmp.Or(activityKinds[l.Kind], l.Kind) + ")"
		}
		words = append(words, word)
	}
	if len(words) == 0 {
		return ""
	}
	return ": " + strings.Join(words, ", ")
}

func activityText(full, laptop json.RawMessage) string {
	var all, own activityReport
	if err := json.Unmarshal(full, &all); err != nil {
		return truncateText(string(full), 3000)
	}
	split := json.Unmarshal(laptop, &own) == nil
	if !split {
		own = all
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Активность за %s, минуты.\n", all.Date)
	if !split {
		b.WriteString("Отделить ноутбук от остального не вышло: в цифрах ниже могут быть зал и дорога.\n")
	}
	t := own.Totals
	fmt.Fprintf(&b, "Работа за ноутбуком по плану %d (из них удалённая %d)%s.\n", (t.Useful+t.Remote)/60, t.Remote/60, listedActivities(own.Activities, false, "useful", "remote"))
	fmt.Fprintf(&b, "Полезное вне плана за ноутбуком %d%s.\n", t.Unplanned/60, listedActivities(own.Activities, false, "unplanned"))
	fmt.Fprintf(&b, "Отдых за ноутбуком %d%s.\n", t.Rest/60, listedActivities(own.Activities, false, "rest"))
	if away := awayFromLaptop(all.Activities, own.Activities); len(away) > 0 {
		a := all.Totals
		fmt.Fprintf(&b, "Не за ноутбуком, по данным бота, это не работа: по плану %d, вне плана %d, отдых %d%s.\n",
			(a.Useful+a.Remote-t.Useful-t.Remote)/60, (a.Unplanned-t.Unplanned)/60, (a.Rest-t.Rest)/60, listedActivities(away, true))
	}
	fmt.Fprintf(&b, "Экран без движения %d, не определено %d.\n", all.Totals.Idle/60, all.Totals.Unknown/60)
	for _, part := range []struct {
		title string
		lines []activityLine
	}{{"Темы", own.Topics}, {"Программы", own.Apps}} {
		if words := listedActivities(part.lines, true); words != "" {
			b.WriteString(part.title + words + ".\n")
		}
	}
	return b.String()
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…(обрезано)"
}

func quoted(quote string, heard []string) bool {
	wanted := wordsOf(quote)
	return len(wanted) > 0 && slices.ContainsFunc(heard, func(said string) bool {
		words := wordsOf(said)
		for i := 0; i+len(wanted) <= len(words); i++ {
			if slices.EqualFunc(words[i:i+len(wanted)], wanted, sameButForTypos) {
				return true
			}
		}
		return false
	})
}
