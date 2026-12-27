package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

// ProfileView is the bot profile with times as HH:MM, the way the user talks about them.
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
	return v
}

// ProfilePatch turns the dialog's profile arguments into the core's profile patch (minutes from midnight).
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
