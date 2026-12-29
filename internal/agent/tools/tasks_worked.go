package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	workedTasks   = 5
	workedWindow  = 90 * 24 * time.Hour
	workedWindows = 8
)

func Pomodoros(base string) TaskOption {
	return func(t *tasksAPI) { t.pomodoro = newRestClient("pomodoro", base) }
}

type deed struct {
	title    string
	ids      map[string]bool
	focusDay string
	focusMin int
	taskDay  string
	taskMin  int
	ticked   bool
}

func newDeed(task rule, all []rule) *deed {
	d := &deed{title: task.Title, ids: map[string]bool{task.ID: true}}
	for _, r := range all {
		if r.copies(task.ID) || sameName(r.Title, task.Title) {
			d.ids[r.ID] = true
		}
	}
	return d
}

func (d *deed) covers(s pomodoroSession) bool {
	return s.TaskID != nil && d.ids[*s.TaskID] || sameName(s.about(), d.title)
}

func (d *deed) countTask(o occurrence, today string) {
	worked := o.ProgressMinutes > 0 || o.Status == statusCompleted
	if !worked || o.Date > today || o.Date < d.taskDay {
		return
	}
	if o.Date > d.taskDay {
		d.taskDay, d.taskMin, d.ticked = o.Date, 0, false
	}
	d.taskMin += o.ProgressMinutes
	d.ticked = d.ticked || o.Status == statusCompleted
}

func (d *deed) countFocus(day string, minutes int) {
	if day < d.focusDay {
		return
	}
	if day > d.focusDay {
		d.focusDay, d.focusMin = day, 0
	}
	d.focusMin += minutes
}

func (d *deed) text(today string) string {
	day := max(d.focusDay, d.taskDay)
	if day == "" {
		return "ни разу: ни помидора, ни прогресса, ни отметки"
	}
	var how []string
	if d.focusDay == day {
		how = append(how, fmt.Sprintf("помидоры %d мин", d.focusMin))
	}
	if d.taskDay == day && d.taskMin > 0 {
		how = append(how, fmt.Sprintf("по задаче засчитано %d мин", d.taskMin))
	}
	if d.taskDay == day && d.ticked {
		how = append(how, "отмечено сделанным")
	}
	return dayWords(day) + ", " + daysAgo(day, today) + ": " + strings.Join(how, ", ")
}

func daysAgo(day, today string) string {
	from, err := time.Parse("2006-01-02", day)
	to, toErr := time.Parse("2006-01-02", today)
	if err != nil || toErr != nil {
		return day
	}
	switch days := int(to.Sub(from).Hours()) / 24; days {
	case 0:
		return "сегодня"
	case 1:
		return "вчера"
	default:
		return fmt.Sprintf("%d дн. назад", days)
	}
}

func (t *tasksAPI) lastWorked(ctx context.Context, all, found []rule) (map[string]string, error) {
	today, err := t.date("")
	if err != nil {
		return nil, err
	}
	deeds := map[string]*deed{}
	for _, task := range found[:min(len(found), workedTasks)] {
		d := newDeed(task, all)
		for id := range d.ids {
			history, err := t.history(ctx, id, today)
			if err != nil {
				return nil, err
			}
			for _, o := range history {
				d.countTask(o, today)
			}
		}
		deeds[task.ID] = d
	}
	note := ""
	if err := t.countPomodoros(ctx, deeds); err != nil {
		note = " (помидоры сейчас недоступны)"
	}
	out := map[string]string{}
	for id, d := range deeds {
		out[id] = d.text(today) + note
	}
	return out, nil
}

func (t *tasksAPI) history(ctx context.Context, taskID, today string) ([]occurrence, error) {
	q := url.Values{"task_id": {taskID}, "to": {today}}
	raw, err := t.c.do(ctx, http.MethodGet, "/api/v1/occurrences?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var list []occurrence
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse occurrences: %w", err)
	}
	return list, nil
}

func (t *tasksAPI) countPomodoros(ctx context.Context, deeds map[string]*deed) error {
	if t.pomodoro == nil {
		return nil
	}
	now := t.today()
	for back := range workedWindows {
		to := now.Add(-time.Duration(back) * workedWindow)
		from := to.Add(-workedWindow)
		if !anyOpen(deeds, to.Format("2006-01-02")) {
			return nil
		}
		q := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
		raw, err := t.pomodoro.do(ctx, http.MethodGet, "/api/v1/sessions?"+q.Encode(), nil)
		if err != nil {
			return err
		}
		for _, s := range sessionsIn(raw) {
			minutes := s.minutes(now)
			if s.Kind != focusKind || minutes == 0 {
				continue
			}
			day := s.Started.In(now.Location()).Format("2006-01-02")
			for _, d := range deeds {
				if d.covers(s) {
					d.countFocus(day, minutes)
				}
			}
		}
	}
	return nil
}

func anyOpen(deeds map[string]*deed, until string) bool {
	for _, d := range deeds {
		if d.focusDay == "" && d.taskDay <= until {
			return true
		}
	}
	return false
}
