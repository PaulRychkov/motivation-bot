package logic

import (
	"fmt"
	"strings"
	"time"
)

var validTones = map[string]bool{
	"gentle": true, "neutral": true, "energetic": true, "strict": true, "humorous": true,
}

func ValidTone(t string) bool {
	return validTones[t]
}

func ValidateProfilePatch(patch map[string]any) (map[string]any, error) {
	updates := map[string]any{}
	for key, val := range patch {
		switch key {
		case "timezone":
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("timezone: ожидалась строка")
			}
			if _, err := time.LoadLocation(s); err != nil {
				return nil, fmt.Errorf("timezone %q: %w", s, err)
			}
			updates["timezone"] = s
		case "quiet_start_min", "quiet_end_min":
			if val == nil {
				updates[key] = nil
				continue
			}
			m, err := toMinutes(key, val)
			if err != nil {
				return nil, err
			}
			updates[key] = m
		case "day_report_min":
			if val == nil {
				updates[key] = nil
				continue
			}
			m, err := toMinutes(key, val)
			if err != nil {
				return nil, err
			}
			updates[key] = m
		case "phone_limit_min":
			if val == nil {
				updates[key] = nil
				continue
			}
			n, ok := toInt(val)
			if !ok || n < 1 || n > 1440 {
				return nil, fmt.Errorf("phone_limit_min: ожидались минуты 1..1440")
			}
			updates[key] = n
		case "morning_plan_min", "evening_review_min":
			m, err := toMinutes(key, val)
			if err != nil {
				return nil, err
			}
			updates[key] = m
		case "free_ping_daily_budget":
			n, ok := toInt(val)
			if !ok || n < 0 {
				return nil, fmt.Errorf("free_ping_daily_budget: ожидалось целое >= 0")
			}
			updates[key] = n
		case "default_tone":
			s, ok := val.(string)
			if !ok || !validTones[s] {
				return nil, fmt.Errorf("default_tone: недопустимое значение %v", val)
			}
			updates[key] = s
		case "persona":
			if val == nil {
				updates[key] = nil
				continue
			}
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("persona: ожидалась строка")
			}
			updates[key] = s
		case "paused_until":
			if val == nil {
				updates[key] = nil
				continue
			}
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("paused_until: ожидалась дата YYYY-MM-DD")
			}
			if _, err := time.Parse(dateLayout, s); err != nil {
				return nil, fmt.Errorf("paused_until %q: %w", s, err)
			}
			updates[key] = s
		case "muted_until":
			if val == nil {
				updates[key] = nil
				continue
			}
			s, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("muted_until: ожидалось время RFC3339")
			}
			at, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return nil, fmt.Errorf("muted_until %q: %w", s, err)
			}
			updates[key] = at.UTC()
		case "messages":
			switches, err := messageSwitches(val)
			if err != nil {
				return nil, err
			}
			updates[key] = switches
		default:
			return nil, fmt.Errorf("неизвестное поле профиля: %s", key)
		}
	}
	if len(updates) == 0 {
		return nil, fmt.Errorf("пустой patch")
	}
	qs, hasQS := updates["quiet_start_min"]
	qe, hasQE := updates["quiet_end_min"]
	if hasQS != hasQE || (hasQS && ((qs == nil) != (qe == nil))) {
		return nil, fmt.Errorf("quiet_start_min и quiet_end_min меняются только парой")
	}
	return updates, nil
}

func messageSwitches(val any) (map[string]bool, error) {
	given, ok := val.(map[string]any)
	if !ok || len(given) == 0 {
		return nil, fmt.Errorf("messages: ожидался объект {вид: true|false}, виды: %s", strings.Join(messageTopics, ", "))
	}
	out := make(map[string]bool, len(given))
	for topic, raw := range given {
		on, isBool := raw.(bool)
		if !KnownTopic(topic) || !isBool {
			return nil, fmt.Errorf("messages: ожидалось true|false для одного из видов %s, получено %q: %v", strings.Join(messageTopics, ", "), topic, raw)
		}
		out[topic] = on
	}
	return out, nil
}

func Muted(until *time.Time, now time.Time) bool {
	return until != nil && now.Before(*until)
}

func toMinutes(key string, val any) (int, error) {
	n, ok := toInt(val)
	if !ok || n < 0 || n > 1439 {
		return 0, fmt.Errorf("%s: ожидались минуты 0..1439", key)
	}
	return n, nil
}

func toInt(val any) (int, bool) {
	switch v := val.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if v != float64(int(v)) {
			return 0, false
		}
		return int(v), true
	}
	return 0, false
}
