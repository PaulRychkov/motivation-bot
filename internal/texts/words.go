package texts

import (
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"
)

const isoDate = "2006-01-02"

var monthsGenitive = [...]string{
	"января", "февраля", "марта", "апреля", "мая", "июня",
	"июля", "августа", "сентября", "октября", "ноября", "декабря",
}

func Plural(n int, one, few, many string) string {
	d := n % 100
	if d < 0 {
		d = -d
	}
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

func Count(n int, one, few, many string) string {
	return fmt.Sprintf("%d %s", n, Plural(n, one, few, many))
}

func Capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

func Uncapitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToLower(r)) + s[size:]
}

func DateRu(t time.Time) string {
	return fmt.Sprintf("%d %s", t.Day(), monthsGenitive[t.Month()-1])
}

func DateRuISO(date string) string {
	t, err := time.Parse(isoDate, date)
	if err != nil {
		return date
	}
	return DateRu(t)
}
