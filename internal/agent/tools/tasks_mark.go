package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

type TaskOption func(*tasksAPI)

func Heard(words ...string) TaskOption {
	return func(t *tasksAPI) {
		said := strings.Join(words, "\n")
		t.said = &said
	}
}

var spokenTime = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:мин|минут[аыу]?|минуток|минут(?:очк|к)[аиу]|час|часа|часу|часов|часок|часика?|часиков|полчаса|полчасика|получас\p{L}*|помидор\p{L}*|pomodoros?|minutes?|hours?)(?:[^\p{L}]|$)|\d\s*(?:м|ч|h|m)(?:[^\p{L}]|$)|\d:\d\d`)

const (
	statusPending   = "pending"
	statusCompleted = "completed"
	statusSkipped   = "skipped"
	statusMissed    = "missed"
)

type markArgs struct {
	Task         string `json:"task"`
	OccurrenceID string `json:"occurrence_id"`
	Date         string `json:"date"`
	Action       string `json:"action"`
	Minutes      int    `json:"minutes"`
}

type markResult struct {
	dayEntry
	StatusWas  string `json:"status_was,omitempty"`
	MinutesWas *int   `json:"done_minutes_was,omitempty"`
}

func (t *tasksAPI) addMark(s *Static) {
	s.Add("tasks_mark",
		"Отметить задачу дня: done — сделана, skip — пропустить в этот день, reopen — снять отметку «сделано» или «пропущено», progress — добавить минуты работы, которые назвал сам Павел (отрицательные — исправить записанное). Своих оценок времени не записывай.",
		obj(map[string]any{
			"task":          prop("string", "название задачи или её id"),
			"occurrence_id": prop("string", "id вхождения, если известен"),
			"date":          prop("string", "день, по умолчанию сегодня"),
			"action":        enumProp([]string{"done", "skip", "reopen", "progress"}, ""),
			"minutes":       prop("integer", "для progress: минуты из слов Павла"),
		}, "action"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in markArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			occ, err := t.findOccurrence(ctx, in.OccurrenceID, in.Task, in.Date)
			if err != nil {
				return "", err
			}
			return t.mark(ctx, occ, in)
		})
}

func (t *tasksAPI) mark(ctx context.Context, occ occurrence, in markArgs) (string, error) {
	verb, body := "", map[string]any{}
	switch in.Action {
	case "done":
		verb = "complete"
	case "skip":
		verb = "skip"
	case "reopen":
		verb = "reopen"
	case "progress":
		if err := t.minutesAreHis(in.Minutes, occ.ProgressMinutes); err != nil {
			return "", err
		}
		verb, body = "progress", map[string]any{"minutes": in.Minutes}
	default:
		return "", fmt.Errorf("action: done, skip, reopen или progress")
	}
	if err := markFits(in.Action, occ); err != nil {
		return "", err
	}
	raw, err := t.c.do(ctx, http.MethodPost, "/api/v1/occurrences/"+occ.ID+"/"+verb, body)
	if err != nil {
		return "", err
	}
	var after occurrence
	if json.Unmarshal(raw, &after) != nil || after.ID == "" {
		return string(raw), nil
	}
	if after.Task == nil {
		after.Task = occ.Task
	}
	out := markResult{dayEntry: after.entry()}
	if occ.Status != "" && occ.Status != after.Status {
		out.StatusWas = occ.Status
	}
	if in.Action == "progress" && occ.Status != "" {
		out.MinutesWas = &occ.ProgressMinutes
	}
	return MustJSON(out), nil
}

func (t *tasksAPI) minutesAreHis(minutes, recorded int) error {
	switch {
	case minutes == 0:
		return fmt.Errorf("для progress нужны минуты, которые назвал сам Павел. Не называл — не выдумывай: сделано — action=done, просто запомнить, что он сделал, — save_note")
	case minutes < 0 && minutes == -recorded:
		return nil
	case t.said != nil && !spokenTime.MatchString(*t.said):
		return fmt.Errorf("Павел не называл, сколько времени это заняло (ни минут, ни часов, ни помидоров), поэтому минуты не записаны. Сделано — action=done; сам факт без времени — save_note")
	}
	return nil
}

func markFits(action string, occ occurrence) error {
	if occ.Status == "" {
		return nil
	}
	title := "задача"
	if occ.Task != nil {
		title = "«" + occ.Task.Title + "»"
	}
	switch {
	case action == "reopen" && occ.Status == statusPending:
		return fmt.Errorf("%s за %s не отмечена ни сделанной, ни пропущенной: снимать нечего", title, occ.Date)
	case action == "reopen" && occ.Status == statusMissed:
		return fmt.Errorf("%s за %s никто не отмечал: «пропущено» поставлено ночью само. Всё-таки сделано — action=done", title, occ.Date)
	case action == "done" && occ.Status == statusCompleted:
		return fmt.Errorf("%s за %s уже отмечена сделанной", title, occ.Date)
	case action == "done" && occ.Status == statusSkipped:
		return fmt.Errorf("%s за %s отмечена пропущенной: сначала action=reopen", title, occ.Date)
	case action == "skip" && occ.Status != statusPending:
		return fmt.Errorf("%s за %s в статусе %s, пропустить можно только неотмеченную: сначала action=reopen", title, occ.Date, occ.Status)
	}
	return nil
}
