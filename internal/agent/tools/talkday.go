package tools

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	dayFromAbout    = "нужен, если день не назван в последнем сообщении: его слова, из которых виден день, дословно. «Выпиши список за вчера», а следом он прислал список — это список за вчера"
	justBeforeShown = 160
	daysTalkedOf    = 60
)

var dayNamed = regexp.MustCompile(`(?i)(?:^|[^\p{L}\d])(сегодня\p{L}*|седня|сёдня|вчера\p{L}*|позавчера\p{L}*|понедельник|вторник|среду|четверг|пятницу|субботу|воскресенье|\d{4}-\d{2}-\d{2}|\d{1,2}\.\d{2}(?:\.\d{4})?)(?:$|[^\p{L}\d])`)

func dayWord(word string) string {
	for stem, day := range map[string]string{"сегодня": "сегодня", "седня": "сегодня", "сёдня": "сегодня", "вчера": "вчера", "позавчера": "позавчера"} {
		if strings.HasPrefix(word, stem) {
			return day
		}
	}
	return word
}

func daysNamed(text string, lived time.Time) []string {
	var out []string
	today, oldest := lived.Format(isoDay), lived.AddDate(0, 0, -daysTalkedOf).Format(isoDay)
	for rest := text; ; {
		at := dayNamed.FindStringSubmatchIndex(rest)
		if at == nil {
			return out
		}
		day, err := parsePastDay(dayWord(strings.ToLower(rest[at[2]:at[3]])), lived)
		rest = rest[at[3]:]
		if err == nil && day <= today && day >= oldest && !slices.Contains(out, day) {
			out = append(out, day)
		}
	}
}

func (s Scope) talkedDay(chosen, from string) error {
	lived := s.today()
	if strings.TrimSpace(from) != "" || len(daysNamed(s.Asked, lived)) > 0 {
		return nil
	}
	if chosen == "" {
		chosen = lived.Format(isoDay)
	}
	days := daysNamed(s.JustBefore, lived)
	if len(days) == 0 || slices.Contains(days, chosen) {
		return nil
	}
	words := []rune(strings.TrimSpace(s.JustBefore))
	return fmt.Errorf("в последнем сообщении день не назван, а прямо перед ним разговор шёл о %s: «%s». Если это продолжение того разговора, передай тот день; если Павел рассказывает о другом дне, повтори вызов и передай в day_from слова, из которых это видно", dayWords(days[len(days)-1]), string(words[:min(len(words), justBeforeShown)]))
}
