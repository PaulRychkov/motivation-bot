package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	defaultMute = 2 * time.Hour
	longestMute = 24 * time.Hour

	almostNow = 15 * time.Minute
	soon      = 3 * time.Hour
)

func EventReport(args json.RawMessage, now time.Time) (models.EventStartRequest, error) {
	var in struct {
		Event     string `json:"event"`
		Title     string `json:"title"`
		TaskID    string `json:"task_id"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at"`
		Cancelled bool   `json:"cancelled"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return models.EventStartRequest{}, err
	}
	out := models.EventStartRequest{TaskID: strings.TrimSpace(in.TaskID), Title: strings.TrimSpace(in.Event), Cancelled: in.Cancelled}
	if out.Title == "" {
		out.Title = strings.TrimSpace(in.Title)
	}
	if out.Title == "" && out.TaskID == "" {
		return out, fmt.Errorf("нужно название события")
	}
	if in.Cancelled {
		return out, nil
	}
	var err error
	if out.StartedAt, err = pastMoment(in.StartedAt, now); err != nil {
		return out, fmt.Errorf("started_at: %w", err)
	}
	if out.EndedAt, err = pastMoment(in.EndedAt, now); err != nil {
		return out, fmt.Errorf("ended_at: %w", err)
	}
	if out.StartedAt != nil && out.EndedAt != nil && out.StartedAt.After(*out.EndedAt) {
		start := out.StartedAt.AddDate(0, 0, -1)
		out.StartedAt = &start
	}
	return out, nil
}

func pastMoment(text string, now time.Time) (*time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" || isNone(text) {
		return nil, nil
	}
	if at, err := time.Parse(time.RFC3339, text); err == nil {
		return &at, nil
	}
	minute, err := ParseClock(text)
	if err != nil {
		return nil, err
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), minute/60, minute%60, 0, 0, now.Location())
	switch ahead := at.Sub(now); {
	case ahead <= 0:
	case ahead <= almostNow:
		at = now
	case ahead > soon:
		at = at.AddDate(0, 0, -1)
	default:
		return nil, fmt.Errorf("%s ещё не наступило, сейчас %s", at.Format("15:04"), now.Format("15:04"))
	}
	return &at, nil
}

func EventReportView(title string, run models.EventRun, loc *time.Location) map[string]any {
	v := map[string]any{"status": "записано", "event": title, "date": run.LocalDate}
	if run.Cancelled {
		v["status"] = "записано: события не было"
		return v
	}
	v["started"] = run.StartedAt.In(loc).Format("15:04")
	if run.EndedAt != nil {
		v["ended"] = run.EndedAt.In(loc).Format("15:04")
	}
	return v
}

func MuteUntil(args json.RawMessage, now time.Time) (*time.Time, error) {
	var in struct {
		Minutes float64 `json:"minutes"`
		Until   string  `json:"until"`
		Off     bool    `json:"off"`
	}
	if len(args) > 0 {
		if err := decodeArgs(args, &in); err != nil {
			return nil, err
		}
	}
	if in.Off {
		return nil, nil
	}
	until := now.Add(defaultMute)
	switch {
	case strings.TrimSpace(in.Until) != "":
		minute, err := ParseClock(in.Until)
		if err != nil {
			return nil, fmt.Errorf("until: %w", err)
		}
		until = time.Date(now.Year(), now.Month(), now.Day(), minute/60, minute%60, 0, 0, now.Location())
		if !until.After(now) {
			until = until.AddDate(0, 0, 1)
		}
	case in.Minutes > 0:
		until = now.Add(time.Duration(in.Minutes * float64(time.Minute)))
	}
	if until.Sub(now) > longestMute {
		until = now.Add(longestMute)
	}
	return &until, nil
}
