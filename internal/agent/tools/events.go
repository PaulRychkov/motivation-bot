package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	defaultMute = 2 * time.Hour
	longestMute = 24 * time.Hour

	almostNow = 15 * time.Minute
	soon      = 3 * time.Hour

	unnamedByPlan   = " (по плану, он это время не называл)"
	unnamedByLength = " (расчётно, по длительности из плана: он это время не называл)"
)

func EventReport(args json.RawMessage, now time.Time) (models.EventStartRequest, error) {
	var in struct {
		Event     string `json:"event"`
		Title     string `json:"title"`
		TaskID    string `json:"task_id"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at"`
		Cancelled bool   `json:"cancelled"`
		JustNow   bool   `json:"just_now"`
		Still     bool   `json:"still"`
		Finished  bool   `json:"finished"`
	}
	if err := decodeArgs(args, &in); err != nil {
		return models.EventStartRequest{}, err
	}
	out := models.EventStartRequest{TaskID: strings.TrimSpace(in.TaskID), Title: strings.TrimSpace(in.Event), Cancelled: in.Cancelled, JustNow: in.JustNow || in.Still, Still: in.Still, Finished: in.Finished && !in.Still}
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
	v["started"] = timeSaid(run.StartedAt, run.StartByPlan, startUnnamed(run), loc)
	if run.EndedAt != nil {
		v["ended"] = timeSaid(*run.EndedAt, run.EndByPlan, unnamedByPlan, loc)
	}
	return v
}

func startUnsaid(in models.EventStartRequest, run models.EventRun, now time.Time) bool {
	return in.Still && in.StartedAt == nil && now.Sub(run.StartedAt) < time.Minute
}

func startUnnamed(run models.EventRun) string {
	if run.EndByPlan {
		return unnamedByPlan
	}
	return unnamedByLength
}

func timeSaid(at time.Time, unnamed bool, how string, loc *time.Location) string {
	clock := at.In(loc).Format("15:04")
	if unnamed {
		return clock + how
	}
	return clock
}

var (
	countedFromNow = regexp.MustCompile(`(?:^|[^\p{L}])(?:назад|только что|сейчас|щас|(?:минут\p{L}*|мин|полчаса|час\p{L}*) как)(?:[^\p{L}]|$)`)
	partOfHour     = regexp.MustCompile(`(?:^|[^\p{L}])(?:пол|без|четверт)`)
	clockDigits    = regexp.MustCompile(`(\d+)(?:[:.]\d{2})?`)
)

var hourWords = [...]string{
	"час|часу|часа|один|одного|первого|первом", "два|двух|второго", "три|трёх|трех|третьего", "четыре|четырёх|четырех|четвёртого|четвертого",
	"пять|пяти|пятого", "шесть|шести|шестого", "семь|семи|седьмого", "восемь|восьми|восьмого", "девять|девяти|девятого",
	"десять|десяти|десятого", "одиннадцать|одиннадцати|одиннадцатого", "двенадцать|двенадцати|двенадцатого|полдень|полдня|полночь|полуночи",
}

func namedTime(said string, at time.Time) bool {
	said = strings.ToLower(said)
	if countedFromNow.MatchString(said) || namedHour(said, at.Hour()) {
		return true
	}
	return partOfHour.MatchString(said) && namedHour(said, (at.Hour()+1)%24)
}

func namedHour(said string, hour int) bool {
	for _, match := range clockDigits.FindAllStringSubmatch(said, -1) {
		if n, err := strconv.Atoi(match[1]); err == nil && (n == hour || n == hour%12 || hour%12 == 0 && n == 12) {
			return true
		}
	}
	word := regexp.MustCompile(`(?:^|[^\p{L}]|пол)(?:` + hourWords[(hour+11)%12] + `)(?:[^\p{L}]|$)`)
	return word.MatchString(said)
}

func keepOnlyNamed(in *models.EventStartRequest, said string) []string {
	var dropped []string
	for _, at := range []**time.Time{&in.StartedAt, &in.EndedAt} {
		if *at != nil && !namedTime(said, **at) {
			dropped = append(dropped, (**at).Format("15:04"))
			*at = nil
		}
	}
	return dropped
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
