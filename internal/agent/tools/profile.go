package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func ProfileView(p models.ChatProfile) map[string]any {
	v := map[string]any{
		"timezone":               p.Timezone,
		"morning_plan":           clockText(p.MorningPlanMin),
		"evening_review":         clockText(p.EveningReviewMin),
		"free_ping_daily_budget": p.FreePingDailyBudget,
		"default_tone":           p.DefaultTone,
	}
	if p.DayReportMin != nil {
		v["day_report"] = clockText(*p.DayReportMin)
	}
	if p.QuietStartMin != nil && p.QuietEndMin != nil {
		v["quiet_hours"] = clockText(*p.QuietStartMin) + "–" + clockText(*p.QuietEndMin)
	}
	if p.PhoneLimitMin != nil {
		v["phone_limit_minutes"] = *p.PhoneLimitMin
	}
	if p.Persona != nil && *p.Persona != "" {
		v["persona"] = *p.Persona
	}
	if p.PausedUntil != nil {
		v["pause_until"] = p.PausedUntil.String()
	}
	if len(p.MessagesOff) > 0 {
		v["turned_off"] = []string(p.MessagesOff)
	}
	return v
}

var messageKinds = []string{
	"morning_plan", "evening_review", "day_report", "praise", "deadline", "meeting", "event_question", "workout_survey", "phone_app", "phone_distraction", "idle_nudge", "ping",
}

const messageKindsAbout = "morning_plan — утренний план, evening_review — вечерний итог, day_report — отчёт о дне, praise — похвала, deadline — сроки задач, meeting — встречи, event_question — «начал собираться?», workout_survey — форма о тренировке, phone_app — телефон перестал присылать данные, phone_distraction — отвлёкся в телефоне, idle_nudge — отдых вместо дела за ноутбуком, ping — остальные сообщения бота по своей инициативе"

var messageControls = map[string]string{
	"morning_plan":      "перенести — update_profile morning_plan",
	"evening_review":    "перенести — update_profile evening_review",
	"day_report":        "перенести — update_profile day_report",
	"meeting":           "отложить про одно дело — mute_nudges event, время дела — tasks_update_task",
	"event_question":    "отложить про одно дело — mute_nudges event",
	"phone_distraction": "лимит — update_profile phone_limit_minutes",
	"ping":              "сколько в день — update_profile free_ping_daily_budget",
}

const messageControlsAll = "любой вид выключается update_profile turn_off и возвращается turn_on; всё на время — mute_nudges, на дни — update_profile pause_until, по часам — quiet_start и quiet_end. Пока он спит, не пишет ничего, утром тоже: всё ждёт, пока он проснётся и возьмёт телефон или ноутбук. Сигнал конца помидора — не сообщение бота: на ноутбуке выключается pomodoro_update_settings sound_enabled, на телефоне этим не выключается"

var messageNames = map[string]string{
	"morning_plan": "утренний план", "evening_review": "вечерний итог", "day_report": "отчёт о дне", "praise": "похвала",
	"deadline": "сроки задач", "meeting": "напоминания о делах со временем", "event_question": "«начал собираться?»",
	"workout_survey": "форма о тренировке", "phone_app": "телефон перестал присылать данные",
	"phone_distraction": "отвлёкся в телефоне", "idle_nudge": "отдых вместо дела", "ping": "остальные свои сообщения",
}

func profileLocation(p models.ChatProfile) *time.Location {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return time.Local
	}
	return loc
}

func ownMessagesView(m models.BotMessages, loc *time.Location) map[string]any {
	kinds := make([]map[string]any, 0, len(m.Kinds))
	for _, k := range m.Kinds {
		v := map[string]any{"kind": k.Kind, "what": messageNames[k.Kind]}
		switch {
		case k.NotSent != "":
			v["not_sent"] = k.NotSent
		case k.Off:
			v["off"], v["when_on"] = true, k.When
		default:
			v["when"] = k.When
		}
		if control := messageControls[k.Kind]; control != "" && k.NotSent == "" {
			v["change"] = control
		}
		kinds = append(kinds, v)
	}
	out := map[string]any{"kinds": kinds, "switches": messageControlsAll}
	if len(m.Once) > 0 {
		var once []string
		for _, day := range m.Once {
			once = append(once, shortDate(day.Date)+": "+onceText(day.Times))
		}
		out["one_day"] = once
	}
	if m.SilentNow != "" {
		out["silent_now"] = m.SilentNow
	}
	if len(m.Quieted) > 0 {
		out["quieted"] = m.Quieted
	}
	for _, s := range m.Snoozed {
		list, _ := out["postponed"].([]string)
		out["postponed"] = append(list, "«"+s.Title+"» до "+s.Until.In(loc).Format("15:04"))
	}
	return out
}

func shortDate(date string) string {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return d.Format("02.01")
}

func onceText(times map[string]int) string {
	var parts []string
	for _, kind := range messageKinds {
		if minute, ok := times[kind]; ok {
			parts = append(parts, messageNames[kind]+" в "+clockText(minute))
		}
	}
	return strings.Join(parts, ", ")
}

func OnceRequest(args json.RawMessage, now time.Time) (models.OnceRequest, bool, error) {
	var in map[string]any
	if err := decodeArgs(args, &in); err != nil {
		return models.OnceRequest{}, false, err
	}
	on, _ := in["only_on"].(string)
	if strings.TrimSpace(on) == "" || isNone(on) {
		return models.OnceRequest{}, false, nil
	}
	date, err := ParseDay(on, now)
	if err != nil {
		return models.OnceRequest{}, false, fmt.Errorf("only_on: %w", err)
	}
	out := models.OnceRequest{Date: date, Times: map[string]*int{}}
	for key, value := range in {
		if key == "only_on" {
			continue
		}
		if !slices.Contains([]string{"morning_plan", "evening_review", "day_report"}, key) {
			return out, false, fmt.Errorf("на один день переносятся только morning_plan, evening_review и day_report; %s — отдельным вызовом без only_on", key)
		}
		text, _ := value.(string)
		if value == nil || isNone(text) {
			out.Times[key] = nil
			continue
		}
		minute, err := ParseClock(text)
		if err != nil {
			return out, false, fmt.Errorf("%s: %w", key, err)
		}
		out.Times[key] = &minute
	}
	if len(out.Times) == 0 {
		return out, false, fmt.Errorf("с only_on нужно время: morning_plan, evening_review или day_report")
	}
	return out, true, nil
}

func onceView(saved models.OnceTimes, usual models.ChatProfile) map[string]any {
	status := "на " + shortDate(saved.Date) + " всё по обычному расписанию"
	if len(saved.Times) > 0 {
		status = "только на " + shortDate(saved.Date) + ": " + onceText(saved.Times) + "; в другие дни без изменений"
	}
	return map[string]any{"status": status, "usual": ProfileView(usual)}
}

func settingsView(p models.ChatProfile, m models.BotMessages) map[string]any {
	view := ProfileView(p)
	for _, k := range m.Kinds {
		switch {
		case k.Kind == "evening_review" && k.NotSent != "":
			delete(view, k.Kind)
		case k.Kind == "day_report" && k.When != "" && !k.Off && k.NotSent == "":
			view[k.Kind] = k.When
		}
	}
	return view
}

func messageSwitches(off, on []string) (map[string]bool, error) {
	out := map[string]bool{}
	for enabled, kinds := range map[bool][]string{false: off, true: on} {
		for _, kind := range kinds {
			if !slices.Contains(messageKinds, kind) {
				return nil, fmt.Errorf("вида сообщений %q нет, есть: %s", kind, strings.Join(messageKinds, ", "))
			}
			if _, twice := out[kind]; twice {
				return nil, fmt.Errorf("%s сразу в turn_off и turn_on", kind)
			}
			out[kind] = enabled
		}
	}
	return out, nil
}

func ProfilePatch(args json.RawMessage, current models.ChatProfile, now time.Time) (map[string]any, error) {
	var in map[string]any
	if err := decodeArgs(args, &in); err != nil {
		return nil, err
	}
	patch := map[string]any{}
	clock := func(key, target string, nullable bool) error {
		raw, ok := in[key]
		if !ok {
			return nil
		}
		s, _ := raw.(string)
		if raw == nil || isNone(s) {
			if !nullable {
				return fmt.Errorf("%s нельзя убрать, только поменять время", key)
			}
			patch[target] = nil
			return nil
		}
		if n, ok := raw.(float64); ok {
			patch[target] = int(n)
			return nil
		}
		m, err := ParseClock(s)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		patch[target] = m
		return nil
	}
	for _, c := range []struct {
		key, target string
		nullable    bool
	}{
		{"morning_plan", "morning_plan_min", false},
		{"evening_review", "evening_review_min", false},
		{"day_report", "day_report_min", true},
		{"quiet_start", "quiet_start_min", true},
		{"quiet_end", "quiet_end_min", true},
	} {
		if err := clock(c.key, c.target, c.nullable); err != nil {
			return nil, err
		}
	}
	if err := completeQuiet(patch, current); err != nil {
		return nil, err
	}
	if v, ok := in["timezone"].(string); ok && v != "" && v != current.Timezone {
		if _, err := time.LoadLocation(v); err != nil {
			return nil, fmt.Errorf("неизвестная таймзона %q", v)
		}
		patch["timezone"] = v
	}
	if v, ok := in["free_ping_daily_budget"]; ok {
		n, ok := v.(float64)
		if !ok || n < 0 {
			return nil, fmt.Errorf("free_ping_daily_budget — неотрицательное число")
		}
		patch["free_ping_daily_budget"] = int(n)
	}
	if v, ok := in["phone_limit_minutes"]; ok {
		n, isNumber := v.(float64)
		if s, _ := v.(string); v == nil || isNone(s) || isNumber && n == 0 {
			patch["phone_limit_min"] = nil
		} else if !isNumber || n < 1 || n > 1440 {
			return nil, fmt.Errorf("phone_limit_minutes — минуты от 1 до 1440, 0 убирает лимит")
		} else {
			patch["phone_limit_min"] = int(n)
		}
	}
	if v, ok := in["default_tone"].(string); ok && v != "" {
		patch["default_tone"] = v
	}
	if v, ok := in["persona"]; ok {
		s, _ := v.(string)
		if v == nil || isNone(s) {
			patch["persona"] = nil
		} else {
			patch["persona"] = s
		}
	}
	if v, ok := in["pause_until"]; ok {
		s, _ := v.(string)
		if v == nil || isNone(s) {
			patch["paused_until"] = nil
		} else {
			loc, err := time.LoadLocation(current.Timezone)
			if err != nil {
				loc = time.Local
			}
			d, err := ParseDay(s, now.In(loc))
			if err != nil {
				return nil, err
			}
			patch["paused_until"] = d
		}
	}
	var switches struct {
		Off []string `json:"turn_off"`
		On  []string `json:"turn_on"`
	}
	if err := decodeArgs(args, &switches); err != nil {
		return nil, err
	}
	kinds, err := messageSwitches(switches.Off, switches.On)
	if err != nil {
		return nil, err
	}
	if len(kinds) > 0 {
		patch["messages"] = kinds
	}
	if len(patch) == 0 {
		var keys []string
		for k := range in {
			keys = append(keys, k)
		}
		return nil, fmt.Errorf("нечего менять (получил: %s)", strings.Join(keys, ", "))
	}
	return patch, nil
}

func completeQuiet(patch map[string]any, current models.ChatProfile) error {
	start, hasStart := patch["quiet_start_min"]
	end, hasEnd := patch["quiet_end_min"]
	switch {
	case hasStart == hasEnd:
		return nil
	case hasStart && start == nil, hasEnd && end == nil:
		patch["quiet_start_min"], patch["quiet_end_min"] = nil, nil
	case hasStart && current.QuietEndMin != nil:
		patch["quiet_end_min"] = *current.QuietEndMin
	case hasEnd && current.QuietStartMin != nil:
		patch["quiet_start_min"] = *current.QuietStartMin
	default:
		return fmt.Errorf("тихих часов ещё нет: передай и quiet_start, и quiet_end")
	}
	return nil
}
