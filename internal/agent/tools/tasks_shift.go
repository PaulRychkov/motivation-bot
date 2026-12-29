package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type shiftArgs struct {
	Date    string   `json:"date"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Minutes *int     `json:"minutes"`
	Tasks   []string `json:"tasks"`
}

type shifted struct {
	task       rule
	start, end int
}

func (in shiftArgs) delta() (int, error) {
	if in.Minutes != nil {
		if in.From != "" || in.To != "" {
			return 0, fmt.Errorf("передай либо from и to, либо minutes")
		}
		return *in.Minutes, nil
	}
	from, err := ParseClock(in.From)
	if err != nil {
		return 0, fmt.Errorf("from: %w", err)
	}
	to, err := ParseClock(in.To)
	if err != nil {
		return 0, fmt.Errorf("to: %w", err)
	}
	return to - from, nil
}

func (t *tasksAPI) addShift(s *Static) {
	s.Add("tasks_shift",
		"Сдвинуть несколько событий одного дня на одно и то же время: «завтра встану в 9 вместо 6, остальное подвинь», «всё на час позже». Новые часы считает программа: from и to — с какого часа на какой сдвигается начало цепочки, или minutes (раньше — с минусом). tasks — все события, которые двигаются вместе. Меняется только этот день. Ответ покажет «было → стало» и наложения на то, что осталось на месте.",
		obj(map[string]any{
			"date":    prop("string", "какой день; по умолчанию сегодня"),
			"from":    prop("string", "HH:MM, прежний час"),
			"to":      prop("string", "HH:MM, новый час"),
			"minutes": prop("integer", "сдвиг в минутах, если назван он, а не часы"),
			"tasks":   listOf(prop("string", "название или id"), "события, которые сдвигаются"),
		}, "tasks"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in shiftArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return t.shift(ctx, in)
		})
}

func (t *tasksAPI) shift(ctx context.Context, in shiftArgs) (string, error) {
	delta, err := in.delta()
	if err != nil {
		return "", err
	}
	if delta == 0 {
		return "", fmt.Errorf("сдвиг нулевой: прежний и новый час совпадают")
	}
	day, err := t.date(in.Date)
	if err != nil {
		return "", err
	}
	occs, err := t.occurrences(ctx, day, "")
	if err != nil {
		return "", err
	}
	moving, staying, err := t.split(ctx, withoutReplaced(occs), day, in.Tasks, delta)
	if err != nil {
		return "", err
	}
	order := slices.Clone(moving)
	slices.SortFunc(order, func(a, b shifted) int { return a.start - b.start })
	moved := []string{}
	for _, m := range order {
		if err := t.shiftOne(ctx, m, day); err != nil {
			return "", shiftStopped(moved, m, err)
		}
		moved = append(moved, fmt.Sprintf("«%s»: %s–%s → %s–%s", m.task.Title, clockText(m.start-delta), clockText(m.end-delta), clockText(m.start), clockText(m.end)))
	}
	out := map[string]any{"status": "сдвинуто только на " + dayWords(day), "moved": moved, "other_days": "не тронуты"}
	if clashes := overlaps(order, staying); len(clashes) > 0 {
		out["overlaps"] = clashes
	}
	return MustJSON(out), nil
}

func shiftStopped(moved []string, m shifted, err error) error {
	if len(moved) == 0 {
		return fmt.Errorf("ничего не сдвинуто, «%s»: %w", m.task.Title, err)
	}
	return fmt.Errorf("сдвинуто: %s; «%s» и следующие — нет: %w", strings.Join(moved, "; "), m.task.Title, err)
}

func (t *tasksAPI) shiftOne(ctx context.Context, m shifted, day string) error {
	in := taskArgs{Task: m.task.ID, StartTime: clockText(m.start), EndTime: clockText(m.end), ApplyTo: day}
	target, only, err := t.changeScope(ctx, m.task, in)
	if err != nil {
		return err
	}
	if only != "" {
		_, err = t.changeDay(ctx, target, only, in)
		return err
	}
	_, err = t.changeRule(ctx, target, in)
	return err
}

func (t *tasksAPI) split(ctx context.Context, occs []occurrence, day string, names []string, delta int) (moving, staying []shifted, err error) {
	wanted := map[string]bool{}
	for _, name := range names {
		found := slices.IndexFunc(occs, func(o occurrence) bool {
			return o.Task != nil && (o.TaskID == strings.TrimSpace(name) || sameName(o.Task.Title, name))
		})
		if found < 0 {
			return nil, nil, fmt.Errorf("на %s нет «%s», ничего не сдвинуто; есть: %s", dayWords(day), name, timedTitles(occs))
		}
		if occs[found].Task.StartTimeMinutes == nil {
			return nil, nil, fmt.Errorf("«%s» без времени начала, сдвигать нечего; ничего не сдвинуто", occs[found].Task.Title)
		}
		if err := changeable(occs[found:found+1], occs[found].Task.Title); err != nil {
			return nil, nil, err
		}
		wanted[occs[found].TaskID] = true
	}
	if len(wanted) == 0 {
		return nil, nil, fmt.Errorf("в tasks назови события, которые сдвигаются; на %s есть: %s", dayWords(day), timedTitles(occs))
	}
	for _, o := range occs {
		if o.Task == nil || o.Task.StartTimeMinutes == nil || o.Status != statusPending {
			continue
		}
		start, lasts := *o.Task.StartTimeMinutes, 0
		if o.Task.EstimatedDurationMinutes != nil {
			lasts = *o.Task.EstimatedDurationMinutes
		}
		if !wanted[o.TaskID] {
			staying = append(staying, shifted{*o.Task, start, start + lasts})
			continue
		}
		start += delta
		if start < 0 || start+lasts > dayMinutes {
			return nil, nil, fmt.Errorf("«%s» после сдвига выходит за пределы дня; ничего не сдвинуто", o.Task.Title)
		}
		moving = append(moving, shifted{*o.Task, start, start + lasts})
	}
	return moving, staying, nil
}

func timedTitles(occs []occurrence) string {
	var out []string
	for _, o := range occs {
		if o.Task != nil && o.Task.StartTimeMinutes != nil {
			out = append(out, o.Task.Title+" "+o.Task.slotText())
		}
	}
	return strings.Join(out, ", ")
}

func overlaps(moving, staying []shifted) []string {
	var out []string
	for _, m := range moving {
		for _, s := range staying {
			if m.start < s.end && s.start < m.end {
				out = append(out, fmt.Sprintf("«%s» %s–%s накладывается на «%s» %s–%s", m.task.Title, clockText(m.start), clockText(m.end), s.task.Title, clockText(s.start), clockText(s.end)))
			}
		}
	}
	return out
}
