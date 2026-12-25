package run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	purposeRows  = "Сверяю со словами"
	purposeFoods = "Сверяю список еды со словами"
	rowsPerCheck = 4
	rowTries     = 2
)

type comparison struct {
	mu    sync.Mutex
	rows  map[string]gate.RowVerdict
	foods map[string][]string
}

func rowKey(line models.MealLine) string {
	line.Said = ""
	return tools.LineText(line)
}

func foodsKey(draft models.MealDraft) string {
	names := make([]string, len(draft.Lines))
	for i, l := range draft.Lines {
		names[i] = markedName(l)
	}
	slices.Sort(names)
	return strings.Join(names, "\n") + besideText(draft.Beside)
}

func besideText(beside []models.DayMeal) string {
	if len(beside) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Еда в других записях этого же дня, она уже записана\n")
	for _, m := range beside {
		fmt.Fprintf(&b, "#%s: %s\n", m.Number, strings.Join(namesOf(m.Lines), "; "))
	}
	return b.String()
}

func markedName(line models.MealLine) string {
	if line.Brand == "" {
		return line.Name + " [без марки]"
	}
	return line.Name + " [марка: " + line.Brand + "]"
}

func namesOf(lines []models.MealLine) []string {
	names := make([]string, len(lines))
	for i, l := range lines {
		names[i] = l.Name
	}
	return names
}

func (c *comparison) verdict(line models.MealLine) (gate.RowVerdict, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, known := c.rows[rowKey(line)]
	return v, known
}

func (c *comparison) keep(line models.MealLine, v gate.RowVerdict) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows == nil {
		c.rows = map[string]gate.RowVerdict{}
	}
	c.rows[rowKey(line)] = v
}

func (c *comparison) list(draft models.MealDraft) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	wrong, known := c.foods[foodsKey(draft)]
	return wrong, known
}

func (c *comparison) keepList(draft models.MealDraft, wrong []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.foods == nil {
		c.foods = map[string][]string{}
	}
	c.foods[foodsKey(draft)] = wrong
}

func (t *turn) checkMeal(ctx context.Context, draft models.MealDraft) (models.MealFaults, error) {
	lines := draft.Lines
	var fresh []models.MealLine
	for _, line := range lines {
		if _, known := t.compared.verdict(line); !known && !line.Judged {
			fresh = append(fresh, line)
		}
	}
	failures := make(chan error, len(fresh)+1)
	var wg sync.WaitGroup
	asked := 0
	start := func(check func() error) {
		asked++
		wg.Add(1)
		go func() {
			defer wg.Done()
			failures <- check()
		}()
	}
	for part := range slices.Chunk(fresh, rowsPerCheck) {
		start(func() error { return t.compareRows(ctx, part, lines) })
	}
	if _, known := t.compared.list(draft); !known {
		start(func() error { return t.compareFoods(ctx, draft) })
	}
	wg.Wait()
	close(failures)
	var failed []error
	for err := range failures {
		if err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) > 0 && len(failed) == asked {
		return models.MealFaults{}, errors.Join(failed...)
	}
	return t.faults(draft), nil
}

func (t *turn) faults(draft models.MealDraft) models.MealFaults {
	var out models.MealFaults
	for _, line := range draft.Lines {
		v, known := t.compared.verdict(line)
		switch {
		case line.Judged:
		case !known:
			out.Unseen = append(out.Unseen, line.Name)
		case v.Foreign:
			out.Foreign = append(out.Foreign, line.Name)
			out.Wrong = append(out.Wrong, line.Name+": "+cmp.Or(v.Wrong, "состав взят от другой еды"))
		case v.Wrong != "":
			if line.Said != "" {
				out.Misread = append(out.Misread, line.Name)
			}
			out.Wrong = append(out.Wrong, line.Name+": "+v.Wrong)
		}
	}
	wrong, known := t.compared.list(draft)
	if !known {
		out.Unseen = append(out.Unseen, "список еды")
	}
	out.Wrong = append(out.Wrong, wrong...)
	return out
}

func (t *turn) compareRows(ctx context.Context, part, all []models.MealLine) error {
	for range rowTries {
		if len(part) == 0 {
			return nil
		}
		verdicts, err := gate.Rows(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeRows+": "+strings.Join(namesOf(part), ", "), t.service.Prompts.Get("meal_check"), t.hisFood()+rowsText(part, all))
		if err != nil {
			return err
		}
		seen := make([]bool, len(part))
		for _, v := range verdicts {
			if v.Row >= 1 && v.Row <= len(part) {
				t.compared.keep(part[v.Row-1], v)
				seen[v.Row-1] = true
			}
		}
		var left []models.MealLine
		for i, line := range part {
			if !seen[i] {
				left = append(left, line)
			}
		}
		part = left
	}
	return nil
}

func rowsText(part, all []models.MealLine) string {
	var b strings.Builder
	b.WriteString("\n\n## Строки для сверки\n")
	for i, line := range part {
		fmt.Fprintf(&b, "%d. %s\n", i+1, tools.LineText(line))
	}
	var others []string
	for _, line := range all {
		if !slices.ContainsFunc(part, func(l models.MealLine) bool { return l.Name == line.Name }) {
			others = append(others, line.Name)
		}
	}
	if len(others) > 0 {
		b.WriteString("\n## Остальные строки таблицы, их сверяют отдельно\n" + strings.Join(others, "; ") + "\n")
	}
	return b.String()
}

func (t *turn) compareFoods(ctx context.Context, draft models.MealDraft) error {
	var b strings.Builder
	b.WriteString("\n\n## Еда в записи\n")
	for i, line := range draft.Lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, markedName(line))
	}
	b.WriteString(besideText(draft.Beside))
	wrong, err := gate.Mistakes(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeFoods, t.service.Prompts.Get("meal_list"), t.hisFood()+b.String())
	if err != nil {
		return err
	}
	t.compared.keepList(draft, wrong)
	return nil
}

func (t *turn) hisFood() string {
	return "## Сообщения Павла, последнее внизу\n" + t.days + "\n" + t.said + "\n\n## На что бот отвечает сейчас\n" + strings.Join(t.attempt.order.Said, "\n")
}

func hisOwn(history []models.DialogMessage) []models.DialogMessage {
	var out []models.DialogMessage
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			out = append(out, m)
		}
	}
	return out
}
