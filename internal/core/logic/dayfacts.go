package logic

import (
	"fmt"
	"slices"
	"time"
)

var eventSourceTexts = map[string]string{
	EventByPlan:      "по плану",
	EventByConfirmed: "старт подтверждён",
	EventByWorkout:   "по браслету",
	EventByChain:     "сдвинуто за фактом",
	EventByWordOnly:  "было, по его словам; время взято по плану, он его не называл",
	EventByEndOnly:   "конец с его слов; начало по плану, он его не называл",
}

type DataStatusInput struct {
	Date           string
	Now            time.Time
	Location       *time.Location
	Phone          *PhoneAppState
	PhoneSilent    time.Duration
	Health         []HealthSession
	Nights         []HealthSession
	LaptopKnown    bool
	LaptopTracking bool
	LaptopUntil    *time.Time
	BandLastSeen   *time.Time
	PhoneUntil     *time.Time
	BandKnownUntil *time.Time
}

func DayFacts(d EventDay, health []HealthSession, date string, loc *time.Location) []string {
	var out []string
	if s := NightSleep(health, date, loc); s != nil {
		out = append(out, nightText(*sleepLine(*s, loc)))
	}
	workouts := make([]WorkoutLine, 0, len(d.Workouts))
	for _, w := range d.Workouts {
		workouts = append(workouts, workoutLine(w, loc))
	}
	if line := workoutsText(workouts); line != "" {
		out = append(out, line)
	}
	for _, p := range d.Phases {
		if !d.offline(p.TaskID) {
			continue
		}
		to := p.End.In(loc).Format("15:04")
		if p.Open {
			to = "идёт сейчас"
		}
		out = append(out, fmt.Sprintf("%s — %s–%s (%s)", p.Title, p.Start.In(loc).Format("15:04"), to, eventSourceTexts[p.Source]))
	}
	out = append(out, d.overslept(NightSleep(health, date, loc), loc)...)
	declined := d.notStartedChains()
	realized := map[string]bool{}
	for _, p := range d.Phases {
		realized[p.TaskID] = true
	}
	for _, e := range d.Events {
		if !e.RequiresPomodoro && declined[e.TaskID] && !realized[e.TaskID] {
			out = append(out, e.Title+" — не начато или не состоялось"+d.unproven([]PlanEvent{e}, loc))
		}
	}
	return out
}

const bandPath = "путь сна и тренировок: браслет → Mi Fitness (отдаёт записи, когда его открывают) → Health Connect на телефоне → Focus или приложение чата → бот; где запись сейчас, отсюда не видно; только если Павел сам сказал, что в Mi Fitness она есть, значит, застряла после Mi Fitness"

const silentPath = "телефон молчит, поэтому ни сон, ни тренировки до бота сейчас не дойдут: сначала на нём надо открыть Focus или приложение чата; "

func DataStatus(in DataStatusInput) []string {
	var out []string
	laptop := "ноутбук: активность записывается"
	switch {
	case !in.LaptopKnown:
		laptop = "ноутбук: нет связи с учётом активности, что на нём происходит — неизвестно"
	case !in.LaptopTracking:
		laptop = "ноутбук: сейчас выключен, не на связи или не записывает активность"
		if silence := LaptopSilence(in.LaptopUntil, in.Now, in.Location); silence != "" {
			laptop += "; " + silence
		}
	}
	out = append(out, laptop)

	phone := "телефон: данных не было ни разу"
	if contact := in.Phone.Contact(); !contact.IsZero() {
		phone = "телефон: данные свежие, последние в " + clockText(contact, in.Now, in.Location)
		if PhoneSilent(in.Phone, in.Now, in.PhoneSilent) {
			phone = "телефон: молчит с " + clockText(contact, in.Now, in.Location) + ", экран и всё после этого неизвестны"
		}
	}
	if in.PhoneUntil != nil && !in.PhoneUntil.IsZero() {
		phone += "; что было на экране, известно по " + clockText(*in.PhoneUntil, in.Now, in.Location)
	}
	out = append(out, withCause(phone, phoneAppCause(in.Phone, aboutScreen)))

	night := NightSleep(in.Health, in.Date, in.Location)
	switch {
	case night == nil:
		sleep := "сон: за эту ночь данных с браслета нет"
		if last := lastSleepEnd(in.Health); !last.IsZero() {
			sleep += ", известен по " + clockText(last, in.Now, in.Location)
		}
		out = append(out, withCause(sleep, phoneAppCause(in.Phone, aboutSleep)))
	case night.Cut:
		out = append(out, "сон: ночь передана браслетом не до конца, только по "+clockText(night.End, in.Now, in.Location)+"; короткой её не называй, остаток придёт, когда Mi Fitness снова отдаст данные")
	default:
		out = append(out, "сон: данные с браслета есть, по "+clockText(night.End, in.Now, in.Location))
	}
	if usual := usualNight(in.Nights, in.Date, in.Location); usual != "" {
		out = append(out, usual)
	}
	path := bandPath
	if !in.Phone.Contact().IsZero() && PhoneSilent(in.Phone, in.Now, in.PhoneSilent) {
		path = silentPath + bandPath
	}
	return append(out, trainingsKnown(in), path)
}

func usualNight(sleeps []HealthSession, date string, loc *time.Location) string {
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		return ""
	}
	var beds, wakes []time.Duration
	for night := day.Add(-NightsForUsual); !night.After(day); night = night.AddDate(0, 0, 1) {
		if s := NightSleep(sleeps, night.Format("2006-01-02"), loc); s != nil && !s.Cut {
			beds, wakes = append(beds, s.Start.Sub(night)), append(wakes, s.End.Sub(night))
		}
	}
	if len(beds) < fewestNights {
		return ""
	}
	clock := func(all []time.Duration) string {
		slices.Sort(all)
		return day.Add(all[len(all)/2]).Format("15:04")
	}
	return fmt.Sprintf("обычно засыпает около %s, встаёт около %s (середина за %d последних ночей)", clock(beds), clock(wakes), len(beds))
}

func trainingsKnown(in DataStatusInput) string {
	known := in.BandKnownUntil
	if known == nil {
		for _, s := range in.Health {
			if known == nil || s.End.After(*known) {
				end := s.End
				known = &end
			}
		}
	}
	const unknownAfter = ", были ли тренировки после этого — неизвестно, пока браслет не передаст данные через Mi Fitness"
	switch {
	case known != nil && in.BandLastSeen != nil:
		return "браслет: тренировки известны по " + clockText(*known, in.Now, in.Location) +
			" (данные пришли " + clockText(*in.BandLastSeen, in.Now, in.Location) + ")" + unknownAfter
	case known != nil:
		return "браслет: тренировки известны по " + clockText(*known, in.Now, in.Location) + unknownAfter
	case in.BandLastSeen != nil:
		return "браслет: последние сон или тренировка пришли " + clockText(*in.BandLastSeen, in.Now, in.Location) + unknownAfter
	}
	return "браслет: сон и тренировки не приходили ни разу, были ли они — неизвестно"
}

func lastSleepEnd(sessions []HealthSession) time.Time {
	var last time.Time
	for _, s := range sessions {
		if s.Kind == PhoneSleep && s.End.After(last) {
			last = s.End
		}
	}
	return last
}
