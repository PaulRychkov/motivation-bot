package forms

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	ChoiceLeast = 2
	ChoiceMost  = 12

	wideOption = 18
)

type Choice struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Multiple bool     `json:"multiple"`
	Picked   []int    `json:"picked"`
	Closed   bool     `json:"closed"`
	Dropped  bool     `json:"dropped"`
}

func NewChoice(question string, options []string, multiple bool) (*Choice, error) {
	c := &Choice{Question: strings.TrimSpace(question), Multiple: multiple}
	for _, o := range options {
		if o = strings.TrimSpace(o); o != "" && !slices.Contains(c.Options, o) {
			c.Options = append(c.Options, o)
		}
	}
	if c.Question == "" || len(c.Options) < ChoiceLeast || len(c.Options) > ChoiceMost {
		return nil, fmt.Errorf("форме нужны вопрос и от %d до %d разных вариантов", ChoiceLeast, ChoiceMost)
	}
	return c, nil
}

func (c *Choice) Press(act string) (Event, error) {
	if c.Closed || c.Dropped {
		return EventNone, ErrUnknownAct
	}
	if act == "ok" && c.Multiple {
		c.Closed = true
		return EventDone, nil
	}
	i, ok := indexed(act, "o", len(c.Options))
	if !ok {
		return EventNone, ErrUnknownAct
	}
	if !c.Multiple {
		c.Picked, c.Closed = []int{i}, true
		return EventDone, nil
	}
	if at := slices.Index(c.Picked, i); at >= 0 {
		c.Picked = slices.Delete(c.Picked, at, at+1)
	} else {
		c.Picked = append(c.Picked, i)
	}
	return EventNone, nil
}

func (c *Choice) Drop() { c.Dropped = true }

func (c *Choice) Answer() string {
	if len(c.Picked) == 0 {
		return "Ничего из этого"
	}
	names := make([]string, 0, len(c.Picked))
	for i, o := range c.Options {
		if slices.Contains(c.Picked, i) {
			names = append(names, o)
		}
	}
	return strings.Join(names, ", ")
}

func (c *Choice) View() View {
	v := View{Kind: KindChoice, Title: c.Question, Rows: [][]Button{}}
	switch {
	case c.Closed:
		v.Text = "Ответ: " + c.Answer()
		return v
	case c.Dropped:
		return v
	}
	narrow := true
	buttons := make([]Button, 0, len(c.Options))
	for i, o := range c.Options {
		b := Button{Text: o, Act: "o" + strconv.Itoa(i)}
		if c.Multiple {
			b.On = check(slices.Contains(c.Picked, i))
		}
		narrow = narrow && utf8.RuneCountInString(o) <= wideOption
		buttons = append(buttons, b)
	}
	if narrow {
		v.Rows = pairs(buttons)
	} else {
		for _, b := range buttons {
			v.Rows = append(v.Rows, []Button{b})
		}
	}
	if c.Multiple {
		v.Text = "Можно отметить несколько."
		v.Rows = append(v.Rows, []Button{{Text: "Готово", Act: "ok", Main: true}})
	}
	return v
}
