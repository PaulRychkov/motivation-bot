package worklog

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	valueLimit   = 160
	summaryLimit = 120
	listedNames  = 4
)

var (
	isoDay   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	uuidLike = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type Entry struct {
	Title      string
	Summary    string
	Error      string
	Request    []models.Field
	Response   []models.Field
	SideEffect bool
}

type call struct {
	tool string
	args map[string]any
	out  string
	data any
}

func newCall(tool, args, output string) call {
	c := call{tool: tool, out: strings.TrimSpace(output)}
	_ = json.Unmarshal([]byte(args), &c.args)
	if c.out != "" {
		_ = json.Unmarshal([]byte(c.out), &c.data)
	}
	return c
}

func (c call) has(key string) bool {
	v, ok := c.args[key]
	return ok && v != nil && v != ""
}

func (c call) str(key string) string {
	switch v := c.args[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return number(v)
	case bool:
		return yesNo(v)
	}
	return ""
}

func (c call) num(key string) (float64, bool) {
	v, ok := c.args[key].(float64)
	return v, ok
}

func (c call) flag(key string) bool {
	v, _ := c.args[key].(bool)
	return v
}

func (c call) list(key string) []any {
	v, _ := c.args[key].([]any)
	return v
}

func (c call) object() map[string]any {
	v, _ := c.data.(map[string]any)
	return v
}

func (c call) array() []any {
	v, _ := c.data.([]any)
	return v
}

func (c call) field(key string) string {
	return scalarText(c.object()[key])
}

func (c call) nested(path ...string) any {
	var v any = c.data
	for _, key := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[key]
	}
	return v
}

func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return number(x)
	case bool:
		return yesNo(x)
	}
	return ""
}

func number(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', -1, 64), ".", ",", 1)
}

func yesNo(v bool) string {
	if v {
		return "да"
	}
	return "нет"
}

func quoted(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return ""
	}
	return "«" + texts.Shorten(s, valueLimit) + "»"
}

func Tool(name, args, output, failure string) Entry {
	c := newCall(name, args, output)
	spec, known := specs[name]
	entry := Entry{SideEffect: tools.ActionLabel(name) != "", Request: c.requestFields()}
	if known && spec.title != nil {
		entry.Title = spec.title(c)
	}
	if entry.Title == "" {
		entry.Title = fallbackTitle(name)
	}
	if failure != "" {
		entry.Error = ToolError(failure)
		return entry
	}
	if known && spec.summary != nil {
		entry.Summary = texts.Shorten(spec.summary(c), summaryLimit)
	}
	if known && spec.response != nil {
		entry.Response = spec.response(c)
	}
	return entry
}

func Done(name, args string) string {
	spec, known := specs[name]
	if !known || spec.done == nil {
		return ""
	}
	return spec.done(newCall(name, args, ""))
}

func fallbackTitle(name string) string {
	if label := tools.ActionLabel(name); label != "" {
		return texts.Capitalize(label)
	}
	return "Выполняю действие"
}

func (c call) requestFields() []models.Field {
	keys := make([]string, 0, len(c.args))
	for key := range c.args {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []models.Field
	for _, key := range keys {
		v := c.args[key]
		if v == nil || v == "" {
			continue
		}
		text := c.valueText(key, v)
		if text == "" {
			continue
		}
		out = append(out, models.Field{Label: labelFor(c.tool, key), Value: text})
	}
	return out
}

func (c call) valueText(key string, v any) string {
	switch x := v.(type) {
	case string:
		return c.stringValue(key, x)
	case float64:
		if key == "weekday" {
			return weekdayName(int(x))
		}
		return number(x)
	case bool:
		return yesNo(x)
	case []any:
		return c.listValue(key, x)
	}
	return ""
}

func (c call) stringValue(key, s string) string {
	s = strings.TrimSpace(s)
	switch {
	case uuidLike.MatchString(s):
		return ""
	case isoDay.MatchString(s):
		return texts.DateRuISO(s)
	case c.tool == "open_skill" && key == "name":
		return SkillTitle(s)
	}
	if enumArgs[key] {
		if word, ok := valueWord(c.tool, s); ok {
			return word
		}
	}
	return texts.Shorten(s, valueLimit)
}

func (c call) listValue(key string, list []any) string {
	if len(list) == 0 {
		return ""
	}
	var names []string
	for _, item := range list {
		switch x := item.(type) {
		case map[string]any:
			for _, k := range []string{"name", "title"} {
				if s, ok := x[k].(string); ok && s != "" {
					names = append(names, s)
					break
				}
			}
		case string:
			if word, ok := valueWord(c.tool, x); ok && enumArgs[key] {
				names = append(names, word)
			} else if !uuidLike.MatchString(x) {
				names = append(names, x)
			}
		case float64:
			if key == "days" || key == "weekdays" {
				names = append(names, weekdayName(int(x)))
			} else {
				names = append(names, number(x))
			}
		}
	}
	if len(names) == 0 {
		return strconv.Itoa(len(list))
	}
	shown := names[:min(len(names), listedNames)]
	text := strings.Join(shown, ", ")
	if len(names) > len(shown) {
		text += fmt.Sprintf(" и ещё %d", len(names)-len(shown))
	}
	return texts.Shorten(text, valueLimit)
}

var weekdayNames = [...]string{"", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота", "воскресенье"}

func weekdayName(n int) string {
	if n >= 1 && n < len(weekdayNames) {
		return weekdayNames[n]
	}
	return strconv.Itoa(n)
}

var dayWords = map[string]string{
	"": "сегодня", "today": "сегодня", "сегодня": "сегодня", "tomorrow": "завтра", "завтра": "завтра",
	"послезавтра": "послезавтра", "yesterday": "вчера", "вчера": "вчера", "позавчера": "позавчера",
}

func dayText(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if word, ok := dayWords[raw]; ok {
		return word
	}
	if isoDay.MatchString(raw) {
		return texts.DateRuISO(raw)
	}
	if t, err := time.Parse("02.01.2006", raw); err == nil {
		return texts.DateRu(t)
	}
	return raw
}

func (c call) day(key string) string {
	return dayText(c.str(key))
}

func (c call) period() string {
	from, to := c.str("from"), c.str("to")
	day := c.day("date")
	switch {
	case from != "" && to != "":
		return fmt.Sprintf("%s, с %s до %s", day, from, to)
	case from != "":
		return fmt.Sprintf("%s, с %s", day, from)
	case to != "":
		return fmt.Sprintf("%s, до %s", day, to)
	}
	return day
}

func countWords(n int, one, few, many, none string) string {
	if n == 0 {
		return none
	}
	return texts.Count(n, one, few, many)
}

func joinFacts(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

func lineCount(s, prefix string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

func figures(label string, v any) string {
	if text := scalarText(v); text != "" {
		return label + " " + text
	}
	return ""
}
