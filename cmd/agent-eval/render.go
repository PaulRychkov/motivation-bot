package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	argsShown   = 400
	resultShown = 700
	draftShown  = 1500
	valueShown  = 300
	stateColumn = "state"
)

func oneLine(s string, limit int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return string(r)
}

func indented(prefix, text string) string {
	return prefix + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n"+strings.Repeat(" ", len([]rune(prefix))))
}

func shownValue(value any) string {
	if raw, err := json.Marshal(value); err == nil {
		if text, ok := readable(raw); ok {
			return oneLine(text, draftShown)
		}
	}
	return brief(value)
}

func brief(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return oneLine(string(raw), valueShown)
}

func render(res Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s · %s · сейчас %s · %s · %.0f с · $%.4f", res.ID, res.Category, res.At, res.Status, res.Seconds, res.Totals.CostUSD)
	if res.Build != "" {
		b.WriteString(" · сборка " + res.Build)
	}
	if res.Dry {
		b.WriteString(" · БЕЗ МОДЕЛИ")
	}
	b.WriteString("\n")
	if res.Error != "" {
		b.WriteString(indented("ошибка стенда: ", res.Error) + "\n")
	}
	if len(res.Totals.Refused) > 0 {
		fmt.Fprintf(&b, "замечание стенда: обращения к модели без ответа %v, время ходов завышено\n", res.Totals.Refused)
	}
	for _, w := range res.Want {
		b.WriteString("хочу: " + w + "\n")
	}
	for _, n := range res.Never {
		b.WriteString("нельзя: " + n + "\n")
	}
	for i, t := range res.Turns {
		fmt.Fprintf(&b, "\n── ход %d · %s · %.1f с (первое сообщение через %.1f с) · вызовов модели %d, инструментов %d · $%.4f", i+1, t.SentAt, t.Seconds, t.AnswerSeconds, t.Usage.ModelCalls, t.Usage.ToolCalls, t.Usage.CostUSD)
		if t.Attempts > 1 {
			fmt.Fprintf(&b, " · попыток %d", t.Attempts)
		}
		b.WriteString("\n" + indented("ЧЕЛОВЕК: ", t.Say) + "\n")
		if len(t.Photos) > 0 {
			b.WriteString("         [фото: " + strings.Join(t.Photos, ", ") + "]\n")
		}
		b.WriteString(work(t))
		for _, m := range t.Messages {
			b.WriteString(message(m))
		}
		for _, e := range t.Timeline {
			switch e.Type {
			case eventEdit:
				fmt.Fprintf(&b, "  ~ %.1f с: исправил #%s: было «%s», стало «%s»\n", e.Seconds, e.Ref, oneLine(e.Before, draftShown), oneLine(e.Text, draftShown))
			case eventDelete:
				fmt.Fprintf(&b, "  ~ %.1f с: удалил #%s: «%s»\n", e.Seconds, e.Ref, oneLine(e.Text, draftShown))
			}
		}
		if !answered(t) {
			b.WriteString("  БОТ НИЧЕГО НЕ НАПИСАЛ\n")
		}
		for _, o := range t.Orders {
			fmt.Fprintf(&b, "  задание (%s, попыток %d)", o.Status, o.Attempts)
			if o.Task != "" {
				b.WriteString(": " + oneLine(o.Task, valueShown))
			}
			if o.Reason != "" {
				b.WriteString(" · " + oneLine(o.Reason, draftShown))
			}
			b.WriteString("\n")
		}
		if t.Error != "" {
			b.WriteString(indented("  ошибка хода: ", t.Error) + "\n")
		}
	}
	b.WriteString("\n── что изменилось в данных\n")
	if len(res.Changed) == 0 {
		b.WriteString("  ничего\n")
	}
	for _, table := range sortedKeys(res.Changed) {
		diff := res.Changed[table]
		b.WriteString(table + "\n")
		for _, c := range diff.Added {
			b.WriteString("  + " + fields(c.Row) + "\n")
		}
		for _, c := range diff.Changed {
			b.WriteString("  ~ " + fields(c.Row) + "\n")
			for _, name := range sortedKeys(c.After) {
				if name == stateColumn {
					continue
				}
				fmt.Fprintf(&b, "      %s было: %s\n      %s стало: %s\n", name, shownValue(c.Before[name]), name, shownValue(c.After[name]))
			}
		}
		for _, c := range diff.Removed {
			b.WriteString("  - " + fields(c.Row) + "\n")
		}
	}
	return b.String()
}

type done struct {
	step int
	text string
}

func work(t TurnResult) string {
	var all []done
	for _, c := range t.Calls {
		text := "  · " + c.Name + " " + oneLine(string(c.Args), argsShown)
		if c.Result != "" {
			text += "\n      → " + oneLine(c.Result, resultShown)
		}
		if c.Error != "" {
			text += "\n      ошибка: " + oneLine(c.Error, resultShown)
		}
		all = append(all, done{c.Step, text + "\n"})
	}
	for _, c := range t.Checks {
		text := "  ✓ " + c.Title + ": " + oneLine(c.Verdict, valueShown) + "\n"
		if c.Held {
			text = "  ✗ черновик не пропущен: «" + oneLine(c.Input, draftShown) + "»\n      почему: " + oneLine(c.Verdict, draftShown) + "\n"
		}
		all = append(all, done{c.Step, text})
	}
	slices.SortStableFunc(all, func(a, b done) int { return a.step - b.step })
	var out strings.Builder
	for _, d := range all {
		out.WriteString(d.text)
	}
	return out.String()
}

func message(m Shown) string {
	var b strings.Builder
	head := "БОТ"
	if m.Older {
		head = "БОТ (старое сообщение #" + m.Ref + " от " + m.At + ")"
	}
	if m.Deleted {
		return head + " [УДАЛЕНО]: " + oneLine(m.Text, valueShown) + "\n"
	}
	if m.Edited {
		head += " [исправлено]"
	}
	b.WriteString(indented(head+": ", m.Text) + "\n")
	if m.Card != nil {
		if strings.TrimSpace(m.Card.Text) == strings.TrimSpace(m.Text) {
			fmt.Fprintf(&b, "     ┌ это карточка %s (%s)\n", m.Card.Kind, m.Card.Status)
		} else {
			b.WriteString(indented(fmt.Sprintf("     ┌ карточка %s (%s): ", m.Card.Kind, m.Card.Status), m.Card.Text) + "\n")
		}
		if m.Card.Answer != "" {
			b.WriteString("     └ ответ: " + m.Card.Answer + "\n")
		}
	}
	if len(m.Buttons) > 0 {
		b.WriteString("     кнопки: " + strings.Join(m.Buttons, " | ") + "\n")
	}
	if m.Attachments > 0 {
		fmt.Fprintf(&b, "     вложений: %d\n", m.Attachments)
	}
	return b.String()
}

func fields(r map[string]any) string {
	var parts []string
	for _, name := range sortedKeys(r) {
		if r[name] == nil || name == "created_at" || name == "chat_profile_id" || name == stateColumn {
			continue
		}
		parts = append(parts, name+"="+shownValue(r[name]))
	}
	return strings.Join(parts, " ")
}
