package portion

import (
	"regexp"
	"strings"
	"unicode"
)

const (
	hourFigure   = `(?:2[0-3]|[01]?\d)`
	minuteFigure = `[0-5]\d`
	dayFigure    = `(?:3[01]|[12]\d|0?[1-9])`
	monthFigure  = `(?:1[0-2]|0?[1-9])`
	monthWords   = `(?:январ|феврал|март|апрел|ма[яй]|июн|июл|август|сентябр|октябр|ноябр|декабр)\p{L}*`
	clockWords   = `(?:час\p{L}*|мин(?:ут\p{L}*)?|утра|утром|вечера|вечером|ночи|ночью|дня|днем|днём)`
	clockLead    = `(?i)(^|[^\p{L}\p{N}])(?:в|к|до|после)\s+`
)

type scheduleMask struct {
	pattern        *regexp.Regexp
	wordEnd        bool
	unlessMeasured bool
}

var scheduleMasks = []scheduleMask{
	{pattern: regexp.MustCompile(`(^|[^\p{N}.,:/])(` + hourFigure + `:` + minuteFigure + `(?::` + minuteFigure + `)?)`)},
	{pattern: regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(?:в|к|до|после|около|ровно|примерно)\s+(` + hourFigure + `\.` + minuteFigure + `)`), unlessMeasured: true},
	{pattern: regexp.MustCompile(`(?i)(^|[^\p{N}.,])(\d{1,2}(?:[.,]\d+)?\s*` + clockWords + `)`), wordEnd: true},
	{pattern: regexp.MustCompile(clockLead + `(` + hourFigure + `)`), unlessMeasured: true},
	{pattern: regexp.MustCompile(`(^|[^\p{N}])(` + dayFigure + `[./]` + monthFigure + `[./]\d{2,4})`)},
	{pattern: regexp.MustCompile(`(^|[^\p{N}.,/])(` + dayFigure + `\.(?:0[1-9]|1[0-2]))`), unlessMeasured: true},
	{pattern: regexp.MustCompile(`(?i)(^|[^\p{N}])(` + dayFigure + `\s+` + monthWords + `)`)},
	{pattern: regexp.MustCompile(`(?i)(^|[^\p{N}])(` + dayFigure + `(?:-?(?:го|е))?\s+числ\p{L}*)`)},
	{pattern: regexp.MustCompile(`(?i)(^|[^\p{N}])((?:19|20)\d{2}\s*(?:год\p{L}*|г\.))`)},
}

func withoutSchedule(message string) string {
	for _, mask := range scheduleMasks {
		message = mask.apply(message)
	}
	return message
}

func (m scheduleMask) apply(text string) string {
	var out strings.Builder
	copied := 0
	for _, at := range m.pattern.FindAllStringSubmatchIndex(text, -1) {
		core := at[4:6]
		if m.goesOn(text[at[1]:]) {
			continue
		}
		out.WriteString(text[copied:core[0]])
		out.WriteByte(' ')
		copied = core[1]
	}
	out.WriteString(text[copied:])
	return out.String()
}

func (m scheduleMask) goesOn(rest string) bool {
	runes := []rune(rest)
	if len(runes) == 0 {
		return false
	}
	switch {
	case unicode.IsDigit(runes[0]):
		return true
	case (runes[0] == '.' || runes[0] == ',') && len(runes) > 1 && unicode.IsDigit(runes[1]):
		return true
	case m.wordEnd && unicode.IsLetter(runes[0]):
		return true
	}
	return m.unlessMeasured && measureFollows(rest)
}

func measureFollows(rest string) bool {
	following := words(rest)
	if len(following) == 0 {
		return false
	}
	if _, _, measure := measureWord(following[0]); measure {
		return true
	}
	_, unit := knownUnit(following[0])
	return unit
}
