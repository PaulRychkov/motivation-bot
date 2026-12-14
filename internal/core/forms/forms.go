package forms

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
)

const (
	KindChoice  = "choice"
	KindWorkout = "workout"
	KindMeal    = "meal"

	callbackPrefix = "f:"
	nameColumn     = 13
)

var ErrUnknownAct = errors.New("кнопка больше не действует")

type Event int

const (
	EventNone Event = iota
	EventSave
	EventDone
	EventCancel
)

type Button struct {
	Text string `json:"text"`
	Act  string `json:"act"`
	On   *bool  `json:"on,omitempty"`
	Main bool   `json:"main,omitempty"`
}

type Table struct {
	Head  []string   `json:"head"`
	Rows  [][]string `json:"rows"`
	Total []string   `json:"total,omitempty"`
}

type View struct {
	Kind  string     `json:"kind"`
	Title string     `json:"title"`
	Text  string     `json:"text,omitempty"`
	Table *Table     `json:"table,omitempty"`
	Note  string     `json:"note,omitempty"`
	Rows  [][]Button `json:"rows"`
}

type Form interface {
	Press(act string) (Event, error)
	View() View
}

func Load(kind string, raw []byte) (Form, error) {
	var f Form
	switch kind {
	case KindChoice:
		f = &Choice{}
	case KindWorkout:
		f = &Workout{}
	case KindMeal:
		f = &Meal{}
	default:
		return nil, fmt.Errorf("неизвестная форма %q", kind)
	}
	if err := json.Unmarshal(raw, f); err != nil {
		return nil, fmt.Errorf("состояние формы: %w", err)
	}
	return f, nil
}

func Callback(id, act string) string { return callbackPrefix + id + ":" + act }

func ParseCallback(data string) (id, act string, ok bool) {
	rest, ok := strings.CutPrefix(data, callbackPrefix)
	if !ok {
		return "", "", false
	}
	id, act, ok = strings.Cut(rest, ":")
	return id, act, ok && id != "" && act != ""
}

func (v View) Keyboard(id string) [][]contracts.TgButton {
	out := make([][]contracts.TgButton, 0, len(v.Rows))
	for _, row := range v.Rows {
		line := make([]contracts.TgButton, 0, len(row))
		for _, b := range row {
			text := b.Text
			if b.On != nil && *b.On {
				text = "☑ " + text
			} else if b.On != nil {
				text = "☐ " + text
			}
			line = append(line, contracts.TgButton{Text: text, Data: Callback(id, b.Act)})
		}
		out = append(out, line)
	}
	return out
}

func (v View) HTML() string {
	var b strings.Builder
	fmt.Fprintf(&b, "<b>%s</b>", html.EscapeString(v.Title))
	if v.Text != "" {
		b.WriteString("\n" + html.EscapeString(v.Text))
	}
	if v.Table != nil {
		b.WriteString("\n<pre>" + html.EscapeString(v.Table.mono()) + "</pre>")
	}
	if v.Note != "" {
		b.WriteString("\n" + html.EscapeString(v.Note))
	}
	return b.String()
}

func (v View) Plain() string {
	parts := []string{v.Title}
	if v.Text != "" {
		parts = append(parts, v.Text)
	}
	if v.Table != nil {
		parts = append(parts, v.Table.plain())
	}
	if v.Note != "" {
		parts = append(parts, v.Note)
	}
	return strings.Join(parts, "\n")
}

func (t Table) lines() [][]string {
	out := append([][]string{t.Head}, t.Rows...)
	if len(t.Total) > 0 {
		out = append(out, t.Total)
	}
	return out
}

func (t Table) mono() string {
	lines := t.lines()
	widths := make([]int, len(t.Head))
	for _, line := range lines {
		for i, cell := range line {
			if i == 0 {
				cell = clip(cell, nameColumn)
			}
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	var b strings.Builder
	for n, line := range lines {
		if n > 0 {
			b.WriteByte('\n')
		}
		for i, cell := range line {
			if i == 0 {
				cell = clip(cell, nameColumn)
				b.WriteString(cell + strings.Repeat(" ", widths[0]-utf8.RuneCountInString(cell)))
				continue
			}
			b.WriteString(" " + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell)) + cell)
		}
	}
	return b.String()
}

func (t Table) plain() string {
	var out []string
	for i, line := range t.lines() {
		if i == 0 {
			continue
		}
		cells := make([]string, 0, len(line))
		for j, cell := range line {
			if j == 0 {
				cells = append(cells, cell+":")
			} else if cell != "" {
				cells = append(cells, t.Head[j]+" "+cell)
			}
		}
		out = append(out, strings.Join(cells, " "))
	}
	return strings.Join(out, "\n")
}

func clip(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:limit-1])) + "…"
}

func check(on bool) *bool { return &on }

func indexed(act, prefix string, size int) (int, bool) {
	raw, ok := strings.CutPrefix(act, prefix)
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(raw)
	return i, err == nil && i >= 0 && i < size
}

func number(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1)
}

func plural(n int, one, few, many string) string {
	d := n % 100
	if d > 10 && d < 20 {
		return many
	}
	switch d % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

func setsText(n int) string {
	return fmt.Sprintf("%d %s", n, plural(n, "подход", "подхода", "подходов"))
}

func pairs(buttons []Button) [][]Button {
	var rows [][]Button
	for i := 0; i < len(buttons); i += 2 {
		rows = append(rows, buttons[i:min(i+2, len(buttons))])
	}
	return rows
}
