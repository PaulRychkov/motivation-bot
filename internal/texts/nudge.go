package texts

import (
	"encoding/json"
	"fmt"
	"strings"
)

const nudgeTitleRunes = 60

func Nudge(context map[string]any) string {
	reason, _ := context["reason"].(string)
	plan := planLine(context["pending_titles"])
	apps := appsLine(context["top_apps"])
	switch reason {
	case "laptop_rest":
		minutes := intValue(context["rest_minutes"])
		if minutes <= 0 {
			return ""
		}
		return fmt.Sprintf("Уже %s отдыха за ноутбуком%s. %sПора поработать — запусти помидор.", Minutes(minutes), restWhat(context), plan)
	case "work_nudge":
		minutes := intValue(context["distracting_minutes"])
		if minutes <= 0 {
			return ""
		}
		return fmt.Sprintf("За последний час %s в телефоне%s, а помидоров давно не было. %sПора поработать — запусти помидор.", Minutes(minutes), apps, plan)
	case "stall_nudge":
		minutes := intValue(context["stall_minutes"])
		if minutes <= 0 {
			return ""
		}
		return fmt.Sprintf("Уже %s без помидоров. %sНачни с одного помидора.", Minutes(minutes), plan)
	case "phone_limit":
		minutes, limit := intValue(context["today_distracting_minutes"]), intValue(context["limit_minutes"])
		if minutes <= 0 || limit <= 0 {
			return ""
		}
		return fmt.Sprintf("Твой дневной лимит отвлечений в телефоне исчерпан: %s из %s%s. На сегодня хватит.", Minutes(minutes), Minutes(limit), apps)
	case "activity_recent":
		minutes := intValue(context["recent_minutes"])
		window := intValue(context["window_minutes"])
		if minutes <= 0 || window <= 0 {
			return ""
		}
		return fmt.Sprintf("За последние %s — %s в телефоне%s. Отложи его и вернись к делу.", Minutes(window), Minutes(minutes), apps)
	}
	return ""
}

func restWhat(context map[string]any) string {
	activity, _ := context["activity"].(string)
	title, _ := context["title"].(string)
	app, _ := context["app"].(string)
	parts := make([]string, 0, 2)
	if activity = strings.TrimSpace(activity); activity != "" {
		parts = append(parts, activity)
	} else if app = strings.TrimSpace(app); app != "" {
		parts = append(parts, app)
	}
	if title = Shorten(strings.TrimSpace(title), nudgeTitleRunes); title != "" {
		parts = append(parts, "«"+title+"»")
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ": ") + ")"
}

func planLine(v any) string {
	var titles []string
	if !decodeInto(v, &titles) {
		return ""
	}
	quoted := make([]string, 0, 3)
	for _, t := range titles {
		if t = strings.TrimSpace(t); t != "" && len(quoted) < 3 {
			quoted = append(quoted, "«"+Shorten(t, nudgeTitleRunes)+"»")
		}
	}
	if len(quoted) == 0 {
		return ""
	}
	return "В планах: " + strings.Join(quoted, ", ") + ". "
}

func appsLine(v any) string {
	var apps []struct {
		Label   string `json:"label"`
		Minutes int    `json:"minutes"`
	}
	if !decodeInto(v, &apps) {
		return ""
	}
	parts := make([]string, 0, 3)
	for _, a := range apps {
		if label := strings.TrimSpace(a.Label); label != "" && a.Minutes > 0 && len(parts) < 3 {
			parts = append(parts, fmt.Sprintf("%s %s", label, Minutes(a.Minutes)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

func decodeInto(v any, out any) bool {
	if v == nil {
		return false
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, out) == nil
}

func Shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}
