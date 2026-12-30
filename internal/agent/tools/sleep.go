package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	sleepPeriod    = 14
	sleepLongest   = 92
	usualNights    = 30
	usualLeast     = 5
	nightEndsHour  = 15
	nightLeast     = 3 * time.Hour
	stagedEnough   = 80
	eveningOfSleep = 18 * 60
	nightCut       = "уснул в %s; браслет передал ночь только до %s, %s. Сколько спал, неизвестно: короткой эту ночь не называй, в средние она не вошла"
	dayMinutes     = 24 * 60
)

type sleptDay struct {
	night *models.JournalEntry
	naps  []models.JournalEntry
}

func staged(e models.JournalEntry) bool {
	f := e.Sleep
	span := int(e.End.Sub(e.At) / time.Minute)
	return f != nil && f.Deep+f.Rem > 0 && span > 0 && (f.Deep+f.Light+f.Rem+f.Awake)*100 >= span*stagedEnough
}

func asleep(e models.JournalEntry) int {
	if e.Sleep != nil && e.Sleep.Asleep > 0 {
		return e.Sleep.Asleep
	}
	return int(e.End.Sub(e.At) / time.Minute)
}

func sleptDays(entries []models.JournalEntry, loc *time.Location) map[string]sleptDay {
	slices.SortStableFunc(entries, func(a, b models.JournalEntry) int { return int(b.End.Sub(b.At) - a.End.Sub(a.At)) })
	out := map[string]sleptDay{}
	for _, e := range entries {
		date := e.End.In(loc).Format(isoDay)
		day := out[date]
		if day.night == nil && (e.End.In(loc).Hour() < nightEndsHour || e.End.Sub(e.At) >= nightLeast) {
			day.night = &e
		} else {
			day.naps = append(day.naps, e)
		}
		out[date] = day
	}
	return out
}

type sleepSums struct {
	nights, phased                 []int
	deep, rem, deepShare, remShare []int
	bed, wake                      []int
}

func sumNights(days map[string]sleptDay, from, to time.Time, loc *time.Location) sleepSums {
	var out sleepSums
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		night := days[d.Format(isoDay)].night
		if night == nil || cutNight(*night) {
			continue
		}
		minutes := asleep(*night)
		out.nights = append(out.nights, minutes)
		bed, wake := night.At.In(loc), night.End.In(loc)
		out.bed = append(out.bed, (bed.Hour()*60+bed.Minute()-eveningOfSleep+dayMinutes)%dayMinutes)
		out.wake = append(out.wake, wake.Hour()*60+wake.Minute())
		if staged(*night) && minutes > 0 {
			out.deep, out.rem = append(out.deep, night.Sleep.Deep), append(out.rem, night.Sleep.Rem)
			out.deepShare, out.remShare = append(out.deepShare, share(night.Sleep.Deep, minutes)), append(out.remShare, share(night.Sleep.Rem, minutes))
		}
	}
	return out
}

func cutNight(e models.JournalEntry) bool { return e.Sleep != nil && e.Sleep.Cut }

func cutWords(e models.JournalEntry, loc *time.Location) string {
	seen := "первой активности после неё не видно"
	if at := e.Sleep.AwakeAt; at != nil {
		seen = "первая активность в " + at.In(loc).Format("15:04")
	}
	return fmt.Sprintf(nightCut, e.At.In(loc).Format("15:04"), e.End.In(loc).Format("15:04"), seen)
}

func share(part, whole int) int { return int(math.Round(100 * float64(part) / float64(whole))) }

func mean(values []int) int {
	sum := 0
	for _, v := range values {
		sum += v
	}
	return int(math.Round(float64(sum) / float64(len(values))))
}

func median(values []int) int {
	sorted := slices.Sorted(slices.Values(values))
	n := len(sorted)
	return (sorted[(n-1)/2] + sorted[n/2]) / 2
}

func clockWords(minutes int) string {
	minutes %= dayMinutes
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func versusUsual(minutes int, usual sleepSums) string {
	if len(usual.nights) < usualLeast {
		return ""
	}
	switch delta := minutes - median(usual.nights); {
	case delta > 0:
		return " (на " + logic.MinutesWords(delta) + " больше обычного)"
	case delta < 0:
		return " (на " + logic.MinutesWords(-delta) + " меньше обычного)"
	}
	return " (как обычно)"
}

func stageWords(e models.JournalEntry, usual sleepSums) string {
	switch {
	case e.Sleep == nil || e.Sleep.Deep+e.Sleep.Rem == 0:
		return "; фаз браслет не записал"
	case !staged(e):
		return fmt.Sprintf("; фазы записаны не за всю ночь (глубокий %d мин, быстрый %d мин), доли не считаю", e.Sleep.Deep, e.Sleep.Rem)
	}
	part := func(name string, minutes int, shares []int) string {
		text := fmt.Sprintf("%s %d мин, %d%%", name, minutes, share(minutes, asleep(e)))
		if len(shares) >= usualLeast {
			text += fmt.Sprintf(" (обычно %d%%)", median(shares))
		}
		return text
	}
	return "; " + part("глубокий", e.Sleep.Deep, usual.deepShare) + "; " + part("быстрый", e.Sleep.Rem, usual.remShare)
}

func spanWords(e models.JournalEntry, loc *time.Location) string {
	return e.At.In(loc).Format("15:04") + "–" + e.End.In(loc).Format("15:04")
}

func (w *Wellness) slept(ctx context.Context, from, to time.Time) (map[string]sleptDay, sleepSums, sleepSums, error) {
	since := to.AddDate(0, 0, 1-usualNights)
	if from.Before(since) {
		since = from
	}
	entries, err := w.bandEntries(ctx, []string{logic.JournalSleep}, since.AddDate(0, 0, -1), to)
	if err != nil {
		return nil, sleepSums{}, sleepSums{}, fmt.Errorf("сон: %w", err)
	}
	loc := w.now().Location()
	days := sleptDays(entries, loc)
	return days, sumNights(days, from, to, loc), sumNights(days, to.AddDate(0, 0, 1-usualNights), to, loc), nil
}

func sleepAverages(period, usual sleepSums, from, to time.Time) string {
	all := int(to.Sub(from)/(24*time.Hour)) + 1
	if len(period.nights) == 0 {
		return fmt.Sprintf("Данных о сне с %s по %s нет.\n", from.Format("02.01"), to.Format("02.01"))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Сон с %s по %s: ночей с данными %d из %d. В среднем спал %s, засыпал в %s, вставал в %s",
		from.Format("02.01"), to.Format("02.01"), len(period.nights), all, logic.MinutesWords(mean(period.nights)), clockWords(mean(period.bed)+eveningOfSleep), clockWords(mean(period.wake)))
	if len(period.deep) > 0 {
		fmt.Fprintf(&b, "; глубокий %d мин (%d%%), быстрый %d мин (%d%%) по %d ночам с фазами", mean(period.deep), mean(period.deepShare), mean(period.rem), mean(period.remShare), len(period.deep))
	}
	b.WriteString(".\n")
	if len(usual.nights) >= usualLeast {
		fmt.Fprintf(&b, "Его обычное (середина за %d дней, %d ночей): спит %s", usualNights, len(usual.nights), logic.MinutesWords(median(usual.nights)))
		if len(usual.deepShare) >= usualLeast {
			fmt.Fprintf(&b, ", глубокий %d%%, быстрый %d%%", median(usual.deepShare), median(usual.remShare))
		}
		b.WriteString(".\n")
	}
	return b.String()
}

func (w *Wellness) sleepText(ctx context.Context, from, to time.Time) (string, error) {
	days, period, usual, err := w.slept(ctx, from, to)
	if err != nil {
		return "", err
	}
	loc, today := w.now().Location(), w.livedDay()
	var b strings.Builder
	b.WriteString(sleepAverages(period, usual, from, to))
	b.WriteString("По ночам (дата — утро подъёма):\n")
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		date := d.Format(isoDay)
		day := days[date]
		b.WriteString("- " + dayWords(date) + ": ")
		switch {
		case day.night != nil && cutNight(*day.night):
			b.WriteString(cutWords(*day.night, loc))
		case day.night != nil:
			b.WriteString(spanWords(*day.night, loc) + ", спал " + logic.MinutesWords(asleep(*day.night)) + versusUsual(asleep(*day.night), usual) + stageWords(*day.night, usual))
		case d.Equal(today):
			b.WriteString("данных об этой ночи ещё нет")
		default:
			b.WriteString("ночь без данных")
		}
		slices.SortFunc(day.naps, func(a, b models.JournalEntry) int { return a.At.Compare(b.At) })
		for _, nap := range day.naps {
			b.WriteString(". Дневной сон " + spanWords(nap, loc) + ", " + logic.MinutesWords(asleep(nap)))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func (w *Wellness) sleepBrief(ctx context.Context) string {
	if w.journal == nil {
		return ""
	}
	to := w.livedDay()
	from := to.AddDate(0, 0, 1-sleepPeriod)
	_, period, usual, err := w.slept(ctx, from, to)
	if err != nil {
		return "Данные о сне сейчас не прочитались.\n"
	}
	return sleepAverages(period, usual, from, to)
}

func (w *Wellness) addSleep(s *Static) {
	s.Add("sleep_overview",
		"Сон по ночам, посчитанный кодом: когда уснул и встал, сколько спал, глубокий и быстрый сон в минутах и доле, отличие ночи от его обычного, дневной сон, средние и ночи без данных. Вызывай на любой вопрос о сне («как спал», «мало ли глубокого», «покажи по дням»). Спрашивает «мало ли», «нормально ли» или что делать — после обзора health_knowledge; фазы суди по доле и длительности всей ночи.",
		obj(map[string]any{
			"from": prop("string", "с какого дня: YYYY-MM-DD; пусто — две недели"),
			"to":   prop("string", "по какой день; пусто — сегодня"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in period
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			from, to, err := w.period(in.From, in.To, sleepPeriod)
			if err != nil {
				return "", err
			}
			if least := to.AddDate(0, 0, 1-sleepLongest); from.Before(least) {
				from = least
			}
			return w.sleepText(ctx, from, to)
		})
}
