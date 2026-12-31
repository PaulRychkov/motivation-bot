package logic

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const (
	DietWeekDays    = 7
	dietLossesNamed = 2
	dietLossLeast   = 1

	dietToday     = "сегодня"
	dietYesterday = "вчера"
	dietWeek      = "за неделю"
)

type DietFacts struct {
	Today, Past tasksclient.Nutrition
}

type DietRating struct {
	Period string   `json:"period"`
	Score  *float64 `json:"score,omitempty"`
	Word   string   `json:"word,omitempty"`
	Why    string   `json:"why_no_score,omitempty"`
}

type DietReview struct {
	Day        *DietRating             `json:"day,omitempty"`
	Week       DietRating              `json:"week"`
	Losses     []tasksclient.ScorePart `json:"losses,omitempty"`
	LossPeriod string                  `json:"losses_period,omitempty"`
	Empty      bool                    `json:"nothing_logged,omitempty"`

	open bool
}

type dietFix struct{ short, excess string }

var dietFixes = map[string]dietFix{
	"kcal":        {short: "добери калорий, не хватает около", excess: "убери лишнее, перебор около"},
	"protein":     {short: "добавь белка: мясо, рыбу, яйца или творог"},
	"fat":         {short: "добавь орехи или масло", excess: "меньше масла, соусов и жирного"},
	"saturated":   {excess: "меньше жирного мяса, сливочного масла и сыра"},
	"fiber":       {short: "добавь овощей, бобовых или цельного зерна"},
	"added_sugar": {excess: "убери сладкое и сладкие напитки"},
	"salt":        {excess: "меньше солёного: соусов, колбас и закусок"},
	"micros":      {short: "разнообразь еду: разные овощи, фрукты и рыба"},
}

func reviewDiet(in DayReportInput) *DietReview {
	f := in.Diet
	if f == nil {
		return nil
	}
	out := &DietReview{Week: ratingOf("за 7 дней", f.Past.Rating), open: in.DayOpen}
	last, logged := lastRatedDay(*f, in.Date)
	if last == nil {
		out.Empty = !logged
		return out
	}
	day := ratingOf(dietPeriod(last.Date, in.Date), last.Rating)
	out.Day = &day
	switch {
	case f.Past.Score != nil:
		out.Losses, out.LossPeriod = dietLosses(f.Past.ScoreParts), dietWeek
	case last.Score != nil:
		out.Losses, out.LossPeriod = dietLosses(last.ScoreParts), day.Period
	}
	return out
}

func ratingOf(period string, r tasksclient.Rating) DietRating {
	return DietRating{Period: period, Score: r.Score, Word: r.ScoreWord, Why: r.ScoreNote}
}

func lastRatedDay(f DietFacts, date string) (last *tasksclient.DayFood, logged bool) {
	for _, day := range append(slices.Clone(f.Past.Days), f.Today.Days...) {
		if day.Meals == 0 {
			continue
		}
		logged = true
		finished := day.Date < date || day.Date == date && day.Score != nil
		if finished && (last == nil || day.Date > last.Date) {
			last = &day
		}
	}
	return last, logged
}

func dietPeriod(day, report string) string {
	if day == report {
		return dietToday
	}
	d, err := time.Parse("2006-01-02", report)
	if err == nil && day == d.AddDate(0, 0, -1).Format("2006-01-02") {
		return dietYesterday
	}
	return "за " + reportDateText(day)
}

func lost(p tasksclient.ScorePart) float64 { return p.Max - p.Points }

func fixFor(p tasksclient.ScorePart) string {
	if p.Fact == nil {
		return ""
	}
	fix := dietFixes[p.Key]
	advice := fix.excess
	if *p.Fact < p.Target {
		advice = fix.short
	}
	if p.Key == "kcal" && advice != "" {
		advice += " " + strconv.Itoa(int(math.Round(math.Abs(*p.Fact-p.Target)/50)*50)) + " ккал"
	}
	return advice
}

func dietLosses(parts []tasksclient.ScorePart) []tasksclient.ScorePart {
	out := slices.DeleteFunc(slices.Clone(parts), func(p tasksclient.ScorePart) bool { return lost(p) < dietLossLeast || fixFor(p) == "" })
	slices.SortStableFunc(out, func(a, b tasksclient.ScorePart) int { return cmp.Compare(lost(b), lost(a)) })
	return out[:min(len(out), dietLossesNamed)]
}

func amountText(v float64) string {
	if v >= 100 {
		return strconv.Itoa(int(math.Round(v)))
	}
	return pointsText(v)
}

func lossText(p tasksclient.ScorePart) string {
	title, fact, target := strings.ToLower(p.Title), amountText(*p.Fact), amountText(p.Target)
	switch {
	case p.Unit == "%":
		return title + " " + fact + " % нормы"
	case *p.Fact < p.Target:
		return title + " " + fact + " из " + target + " " + p.Unit
	}
	return title + " " + fact + " " + p.Unit + " при норме " + target
}

func (r DietRating) scoreWords(unit string) string {
	line := r.Period + " " + pointsText(*r.Score) + unit
	if r.Word != "" {
		line += " (" + r.Word + ")"
	}
	return line
}

func (r DietRating) unrated() string {
	return "за " + strings.TrimPrefix(r.Period, "за ") + " без оценки (" + r.Why + ")"
}

func (d *DietReview) scoreLine() string {
	var rated []string
	why := ""
	if d.Day != nil && d.Day.Score != nil {
		rated = append(rated, d.Day.scoreWords(" из 100"))
	}
	if d.Week.Score != nil {
		unit := ""
		if len(rated) == 0 {
			unit = " из 100"
		}
		rated = append(rated, d.Week.scoreWords(unit))
	}
	switch {
	case d.Day != nil && d.Day.Score == nil && d.Day.Why != "":
		why = d.Day.unrated()
	case d.Week.Score == nil && d.Week.Why != "":
		why = d.Week.unrated()
	}
	parts := []string{}
	if len(rated) > 0 {
		parts = append(parts, strings.Join(rated, ", "))
	}
	if why != "" {
		parts = append(parts, why)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Рацион: " + strings.Join(parts, "; ")
}

func (d *DietReview) lossLine() string {
	if len(d.Losses) == 0 {
		return ""
	}
	named := make([]string, 0, len(d.Losses))
	for _, p := range d.Losses {
		named = append(named, lossText(p))
	}
	head := "Балл рациона снижают"
	if len(named) == 1 {
		head = "Балл рациона снижает"
	}
	period := d.LossPeriod
	if period == dietWeek {
		period += ", в среднем в день"
	}
	return head + " (" + period + "): " + strings.Join(named, ", ") + ". " + capitalized(fixFor(d.Losses[0]))
}

func (f FoodLine) verdict() string {
	if f.Meals < mealsForConclusion || f.KcalGoal <= 0 && f.ProteinGoal <= 0 {
		return ""
	}
	var out []string
	if f.KcalGoal > 0 && absInt(f.Kcal-f.KcalGoal)*10 > f.KcalGoal {
		word := "меньше"
		if f.Kcal > f.KcalGoal {
			word = "больше"
		}
		out = append(out, "калорий "+word+" нормы")
	}
	if f.ProteinGoal > 0 && f.Protein*10 < f.ProteinGoal*9 {
		out = append(out, "белка мало")
	}
	if len(out) == 0 {
		return "в норме"
	}
	return strings.Join(out, ", ")
}

func foodLines(f *FoodLine, d *DietReview) []string {
	today := "сегодня"
	if d != nil && !d.open {
		today = "в этот день"
	}
	rated := d != nil && d.Day != nil && d.Day.Period == dietToday && d.Day.Score != nil
	var out []string
	switch {
	case d != nil && d.Empty:
		return []string{"Еда за 7 дней не записана — оценивать нечего"}
	case f != nil && f.Meals > 0:
		line := foodText(f)
		if verdict := f.verdict(); verdict != "" && !rated {
			line += " — " + verdict
		}
		out = append(out, line)
	case d != nil:
		out = append(out, "Еда "+today+" не записана")
	}
	if d == nil {
		return out
	}
	for _, line := range []string{d.scoreLine(), d.lossLine()} {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func capitalized(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return strings.ToUpper(string(first)) + s[size:]
}
