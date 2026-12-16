package gate

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	complaintRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + strings.Join([]string{
		`(?:про)?игнор\p{L}*`,
		`бред\p{L}*`,
		`чушь|ерунд\p{L}+`,
		`не\s*соответств\p{L}*`,
		`(?:0|ноль|никаких)\s+изменений`,
		`ничего\s+не\s+(?:измен|помен|меня|сдела)\p{L}*`,
		`не\s+(?:выполнен\p{L}*|выполня(?:ет\p{L}*|ешь|ть|ются)|измени\p{L}+сь|меня(?:ется|ются)|поменя\p{L}+сь)`,
		`вместо\s+(?:выполнени\p{L}+\s+)?(?:задани|работ|ответ)\p{L}*`,
		`сколько\s+раз`,
		`спор(?:ить|ишь)`,
		`наруш(?:ен|а)\p{L}*`,
		`(?:анализ|оценк|цифр|числ|данн|ответ|расч[её]т|запис)\p{L}*[^.!?\n]{0,40}(?:неверн|неправильн|ошиб|не\s+(?:верн|сход|то))\p{L}*`,
		`(?:это|всё|все|опять|снова)\s+не\s+то`,
	}, `|`) + `)(?:[^\p{L}]|$)`)

	refusalRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + strings.Join([]string{
		`не\s+(?:могу|смогу|умею|в\s+силах)`,
		`невозможн\p{L}+`,
		`нельзя\s+\p{L}+ть`,
		`(?:цифры|числа|оценка|данные)\s+не\s+(?:измен|помен)\p{L}+`,
	}, `|`) + `)(?:[^\p{L}]|$)`)

	handBackRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + strings.Join([]string{
		`назови|пришли|скинь|уточни|подскажи|подтверди`,
		`дай(?:те)?,?\s+(?:мне|пожалуйста|реальн\p{L}+|точн\p{L}+|порци\p{L}+|вес\p{L}*)`,
		`(?:на)?пиши,?\s+(?:мне|вес\p{L}*|порци\p{L}+|сколько|реальн\p{L}+|как\p{L}+|словами|что)`,
		`скажи,?\s+(?:мне|вес\p{L}*|порци\p{L}+|сколько|реальн\p{L}+|как\p{L}+|одно|их|словами|что)`,
		`скажи\s*[«"]`,
		`жду\s+(?:ответа|тво\p{L}+|от\s+тебя)`,
		`нужн\p{L}+\s+(?:тво\p{L}+|реальн\p{L}+|точн\p{L}+|записи)`,
		`если\s+(?:дашь|скажешь|назов[её]шь|пришл[её]шь)`,
		`без\s+(?:тво\p{L}+|этих|точных|реальных)\s+(?:\p{L}+\s+)?(?:данных|порций|вес\p{L}+|цифр\p{L}*)`,
	}, `|`) + `)`)

	absenceRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` + strings.Join([]string{
		`(?:данн|сведени|информаци)\p{L}*[^.!?\n]{0,40}(?:нет|отсутств\p{L}+|не\s+(?:вижу|приш\p{L}+|присла\p{L}+|поступ\p{L}+|дош\p{L}+))`,
		`(?:нет|не\s+вижу|не\s+приш\p{L}+|отсутств\p{L}+)\s+(?:\p{L}+\s+){0,3}(?:данн|сведени|информаци|доступ)\p{L}*`,
	}, `|`) + `)(?:[^\p{L}]|$)`)

	brokenRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:core\s+\d{3}|(?:core|сервис\s+tasks)\s+недоступ\p{L}*|internal\s+server\s+error|sqlite\d?|невалидные\s+аргументы)(?:[^\p{L}]|$)`)

	numberRe = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
)

func Complains(text string) bool { return complaintRe.MatchString(text) }

func dodges(text string) (string, bool) {
	for _, re := range []*regexp.Regexp{refusalRe, handBackRe} {
		if found := strings.TrimSpace(re.FindString(text)); found != "" {
			return strings.Trim(found, " .,;:!?«»\"()—-\n"), true
		}
	}
	return "", false
}

func brokenInside(text string) bool { return brokenRe.MatchString(text) }

func claimsAbsence(text string) bool { return absenceRe.MatchString(text) }

func numbers(text string) []string {
	found := numberRe.FindAllString(text, -1)
	for i, n := range found {
		found[i] = strings.ReplaceAll(n, ",", ".")
	}
	return found
}

func onlyFigures(text string, count int) bool {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) })
	for _, w := range words {
		if len([]rune(w)) > labelRunes {
			return false
		}
	}
	return len(numbers(text)) == count && len(words) <= count+1
}

const (
	fewestFigures = 2
	labelRunes    = 4
)

func sameFigures(draft string, earlier []string) bool {
	now := numbers(draft)
	if len(now) < fewestFigures {
		return false
	}
	for _, text := range earlier {
		before := numbers(text)
		same := len(before) > 0
		for _, n := range now {
			same = same && slices.Contains(before, n)
		}
		if same {
			return true
		}
	}
	return false
}

func plain(text string) string {
	text = strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

const (
	quoteShare = 0.8
	stemRunes  = 5
)

func stem(word string) string {
	r := []rune(word)
	return string(r[:min(len(r), stemRunes)])
}

func found(quote, where string) bool {
	q, w := plain(quote), plain(where)
	if q == "" || w == "" {
		return false
	}
	if strings.Contains(" "+w+" ", " "+q+" ") {
		return true
	}
	known := map[string]bool{}
	for _, word := range strings.Fields(w) {
		known[stem(word)] = true
	}
	words, met := strings.Fields(q), 0
	for _, word := range words {
		if known[stem(word)] {
			met++
		}
	}
	return float64(met) >= quoteShare*float64(len(words))
}
