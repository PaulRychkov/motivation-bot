package verify

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	clockRe    = regexp.MustCompile(`(?:^|[^\d:.])([01]?\d|2[0-3]):([0-5]\d)`)
	spokenRe   = regexp.MustCompile(`(?:^|[^\d:.])([01]?\d|2[0-3]) ([0-5]\d)(?:[^\d]|$)`)
	hourRe     = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:в|к|с|до|около|после)\s+([01]?\d|2[0-3])(?:\s+(?:час|утра|вечера|дня|ночи)|[^\d:]|$)`)
	rangeRe    = regexp.MustCompile(`([01]?\d|2[0-3]):([0-5]\d)\s*[–—-]\s*(?:\d{2}\.\d{2}\s+)?([01]?\d|2[0-3]):([0-5]\d)`)
	durationRe = regexp.MustCompile(`(?i)(?:^|[^\d:.,])(?:(\d{1,3})\s*(?:часов|часа|час|ч)(?:[^\p{L}]|$)\s*)?(?:(\d{1,4})\s*(?:минуты|минуту|минут|мин|м)(?:[^\p{L}]|$))?`)
	numberRe   = regexp.MustCompile(`\d+`)
	doneRe     = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(ты\s+|павел\s+)?(записал|добавил|создал|перен[её]с|удалил|отметил|запустил|остановил|поставил|изменил|исправил|сохранил|запомнил|отключил|включил|поправил|обновил|сделал)(?:[^\p{L}]|$)`)
)

type Evidence struct {
	clocks  map[int]bool
	minutes map[int]bool
	numbers map[int]bool
}

func Gather(texts ...string) Evidence {
	e := Evidence{clocks: map[int]bool{}, minutes: map[int]bool{}, numbers: map[int]bool{}}
	for _, text := range texts {
		for _, re := range []*regexp.Regexp{clockRe, spokenRe} {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				e.clocks[clock(m[1], m[2])] = true
			}
		}
		for _, m := range hourRe.FindAllStringSubmatch(text, -1) {
			h := number(m[1])
			e.clocks[h*60] = true
			if h < 12 {
				e.clocks[(h+12)*60] = true
			}
		}
		for _, m := range rangeRe.FindAllStringSubmatch(text, -1) {
			e.minutes[(clock(m[3], m[4])-clock(m[1], m[2])+24*60)%(24*60)] = true
		}
		for _, d := range durations(text) {
			e.minutes[d.minutes] = true
		}
		for _, n := range numberRe.FindAllString(text, -1) {
			if len(n) < 7 {
				e.numbers[number(n)] = true
			}
		}
	}
	return e
}

type span struct {
	minutes int
	words   string
}

func durations(text string) []span {
	var out []span
	for _, m := range durationRe.FindAllStringSubmatch(text, -1) {
		if m[1] == "" && m[2] == "" {
			continue
		}
		out = append(out, span{minutes: number(m[1])*60 + number(m[2]), words: strings.Trim(m[0], " \t\r\n.,;:!?()[]«»\"—–-")})
	}
	return out
}

func clock(h, m string) int { return number(h)*60 + number(m) }

func number(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (e Evidence) Unknown(draft string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, m := range clockRe.FindAllStringSubmatch(draft, -1) {
		if !e.clocks[clock(m[1], m[2])] {
			add(m[1] + ":" + m[2])
		}
	}
	for _, d := range durations(draft) {
		if !e.minutes[d.minutes] && !e.numbers[d.minutes] {
			add(d.words)
		}
	}
	return out
}

type Check struct {
	Facts   []string
	Plans   []string
	Minute  int
	Changes int
}

func (c Check) Figures(draft string) (unknown []string, remarks []string) {
	facts := Gather(c.Facts...)
	unknown = Gather(append(append([]string{}, c.Facts...), c.Plans...)...).Unknown(draft)
	if len(unknown) > 0 {
		remarks = append(remarks, fmt.Sprintf("В данных нет дословно: %s. Найди подтверждение или убери.", strings.Join(unknown, ", ")))
	}
	if planned := c.onlyPlanned(draft, facts, unknown); len(planned) > 0 {
		remarks = append(remarks, fmt.Sprintf("Время %s есть только в плане, по журналу это не подтверждено. Не пиши его так, будто это было.", strings.Join(planned, ", ")))
	}
	return unknown, remarks
}

func (c Check) onlyPlanned(draft string, facts Evidence, unknown []string) []string {
	skip := map[string]bool{}
	for _, u := range unknown {
		skip[u] = true
	}
	var out []string
	for _, m := range clockRe.FindAllStringSubmatch(draft, -1) {
		words, at := m[1]+":"+m[2], clock(m[1], m[2])
		if !skip[words] && at < c.Minute && !facts.clocks[at] {
			skip[words] = true
			out = append(out, words)
		}
	}
	return out
}

func (c Check) Remarks(draft string) []string {
	_, out := c.Figures(draft)
	if strings.Contains(draft, "?") {
		out = append(out, "В ответе есть вопрос. Если ответ можно найти в журнале, переписке или инструментах либо решить самому — сделай это и вопрос убери.")
	}
	if c.Changes == 0 {
		for _, m := range doneRe.FindAllStringSubmatch(draft, -1) {
			if m[1] == "" {
				out = append(out, fmt.Sprintf("Написано «%s», но ни один меняющий инструмент не отработал. Вызови его или не говори, что сделано.", strings.ToLower(m[2])))
				break
			}
		}
	}
	return out
}
