package logic

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	silenceJoin   = 5 * time.Minute
	silenceStamp  = "02.01 15:04"
	silencesShown = 40
)

type Silence struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type DataArrival struct {
	OccurredAt time.Time
	CreatedAt  time.Time
}

func LateData(arrivals []DataArrival, silentAfter time.Duration) []Silence {
	var out []Silence
	for _, a := range arrivals {
		if silentAfter > 0 && a.CreatedAt.Sub(a.OccurredAt) > silentAfter {
			out = append(out, Silence{From: a.OccurredAt, To: a.CreatedAt})
		}
	}
	return out
}

func MergeSilences(silences []Silence, since, until time.Time) []Silence {
	sorted := slices.Clone(silences)
	slices.SortFunc(sorted, func(a, b Silence) int { return a.From.Compare(b.From) })
	var merged []Silence
	for _, s := range sorted {
		if last := len(merged) - 1; last >= 0 && !s.From.After(merged[last].To.Add(silenceJoin)) {
			if s.To.After(merged[last].To) {
				merged[last].To = s.To
			}
			continue
		}
		merged = append(merged, s)
	}
	out := merged[:0]
	for _, s := range merged {
		if s.To.After(since) && s.From.Before(until) {
			out = append(out, s)
		}
	}
	return out
}

func silenceLine(from, to time.Time, loc *time.Location) models.PhoneSilence {
	minutes := int(to.Sub(from).Minutes())
	return models.PhoneSilence{From: from.In(loc).Format(silenceStamp), To: to.In(loc).Format(silenceStamp), Minutes: minutes, Duration: DurationText(minutes)}
}

var checkWords = map[string]string{PhoneCheckOK: "в порядке", PhoneCheckMissing: "нет", PhoneCheckWarn: "под вопросом", PhoneCheckUnknown: "неизвестно"}

func PhoneLinkReport(closed []Silence, st *PhoneAppState, since, now time.Time, silentAfter time.Duration, loc *time.Location) models.PhoneLink {
	out := models.PhoneLink{
		Since: since.In(loc).Format(silenceStamp),
		Rule:  fmt.Sprintf("молчанием считается больше %s без связи с телефоном; завершённые эпизоды посчитаны по опоздавшим данным и пропущенным сигналам приложения, поэтому начало — не раньше первых опоздавших данных", DurationText(int(silentAfter.Minutes()))),
	}
	var total time.Duration
	open := time.Time{}
	if st != nil && !st.ReceivedAt.IsZero() && silentAfter > 0 && now.Sub(st.unheardSince()) > silentAfter {
		open = st.unheardSince()
	}
	for _, s := range closed {
		if !open.IsZero() && !s.To.Before(open) {
			continue
		}
		total += s.To.Sub(s.From)
		out.Silences = append(out.Silences, silenceLine(s.From, s.To, loc))
	}
	out.Count, out.Total = len(out.Silences), DurationText(int(total.Minutes()))
	if len(out.Silences) > silencesShown {
		out.Silences = out.Silences[len(out.Silences)-silencesShown:]
	}
	if !open.IsZero() {
		line := silenceLine(open, now, loc)
		line.To = ""
		out.Open = &line
		out.TotalWithOpen = DurationText(int((total + now.Sub(open)).Minutes()))
	}
	if st == nil || st.ReceivedAt.IsZero() {
		out.LastContact = "приложение телефона ни разу не выходило на связь"
		return out
	}
	out.LastContact = st.ReceivedAt.In(loc).Format(silenceStamp)
	hb := st.Heartbeat
	out.Version = hb.AppVersion
	if !hb.Enabled {
		out.Checks = append(out.Checks, "сбор выключен в приложении")
	}
	for _, c := range hb.Checks {
		line := c.Title + ": " + checkWords[c.State]
		if c.State != PhoneCheckOK && c.Detail != "" {
			line += " (" + strings.TrimRight(c.Detail, ".") + ")"
		}
		out.Checks = append(out.Checks, line)
	}
	for _, e := range hb.Exits {
		if at, err := time.Parse(time.RFC3339, e.At); err == nil && at.After(since) {
			out.Exits = append(out.Exits, at.In(loc).Format(silenceStamp)+" "+classifyExit(e).what+" ("+e.Text+")")
		}
	}
	return out
}
