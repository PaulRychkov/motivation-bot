package logic

import "time"

const (
	phoneMeasuredShare = 0.7
	phoneBlindAfter    = 30 * time.Minute
	laptopSilentAfter  = 2 * time.Hour
)

type screenCoverage struct {
	phoneUntil time.Time
	laptop     bool
}

func coverageOf(in DayReportInput, laptopRecorded bool) screenCoverage {
	c := screenCoverage{laptop: laptopRecorded}
	if in.Phone == nil {
		return c
	}
	for _, at := range []*time.Time{in.Phone.CoveredUntil, in.Phone.LastEventAt} {
		if at != nil && at.After(c.phoneUntil) {
			c.phoneUntil = *at
		}
	}
	return c
}

func (c screenCoverage) phoneSees(at time.Time) bool {
	return at.Before(c.phoneUntil)
}

func (c screenCoverage) settle(classes []DayClass, from time.Time) {
	for i, class := range classes {
		if class != ClassAway && class != ClassUnknown {
			continue
		}
		classes[i] = ClassUnknown
		if c.laptop && c.phoneSees(from.Add(time.Duration(i)*time.Minute)) {
			classes[i] = ClassAway
		}
	}
}

func (c screenCoverage) phoneMinutes(from time.Time, window int) int {
	if !c.phoneUntil.After(from) {
		return 0
	}
	return min(int(c.phoneUntil.Sub(from)/time.Minute), window)
}

type BlindLine struct {
	What   string `json:"what"`
	Reason string `json:"reason,omitempty"`
	Remedy string `json:"remedy,omitempty"`
}

func blindLines(in DayReportInput, r DayReport, cover screenCoverage, loc *time.Location) []BlindLine {
	out := []BlindLine{}
	if !in.TasksOK {
		out = append(out, BlindLine{What: "задачи", Reason: withReason("сервис задач не ответил", in.TasksErr)})
	}
	if !in.SessionsOK {
		out = append(out, BlindLine{What: "помидоры", Reason: withReason("сервер помидоров не ответил", in.SessionsErr)})
	}
	switch {
	case in.Laptop == nil:
		out = append(out, BlindLine{What: "ноутбук", Reason: withReason("сервер помидоров не ответил", in.LaptopErr)})
	case !in.Laptop.Recorded():
		out = append(out, BlindLine{What: "ноутбук", Reason: "за день ни одной записи: он был выключен или приложение помидора не работало"})
	case in.Laptop.Until != nil && in.To.Sub(*in.Laptop.Until) >= laptopSilentAfter:
		out = append(out, BlindLine{What: "ноутбук с " + in.Laptop.Until.In(loc).Format("15:04"), Reason: "он выключен или без сети"})
	}
	phone := ""
	switch {
	case r.PhoneSummaryAt != "":
	case !cover.phoneUntil.After(in.From):
		phone = "телефон весь день"
	case in.To.Sub(cover.phoneUntil) >= phoneBlindAfter:
		phone = "телефон с " + cover.phoneUntil.In(loc).Format("15:04")
	}
	sleepless := r.Sleep == nil
	if phone == "" && !sleepless {
		return out
	}
	reason, remedy := phoneBlindness(in)
	switch {
	case phone != "" && sleepless:
		out = append(out, BlindLine{What: phone + " и сон за ночь", Reason: reason, Remedy: remedy})
	case phone != "":
		out = append(out, BlindLine{What: phone, Reason: reason, Remedy: remedy})
	case in.PhoneApp != nil && !in.PhoneApp.Heartbeat.Enabled:
		out = append(out, BlindLine{What: "сон за ночь", Reason: reason, Remedy: remedy})
	default:
		out = append(out, BlindLine{What: "сон за ночь", Reason: firstString(phoneAppCause(in.PhoneApp, aboutSleep), "браслет не передал его на телефон"), Remedy: "открой Mi Fitness, сон подтянется"})
	}
	return out
}

func lacksAccess(hb PhoneAppHeartbeat) bool {
	access, _ := splitMissing(hb.MissingRequired())
	return len(access) > 0
}

func phoneBlindness(in DayReportInput) (reason, remedy string) {
	app := in.PhoneApp
	switch {
	case app == nil || app.ReceivedAt.IsZero():
		return "от Focus не приходило ничего", "открой Focus на телефоне"
	case !app.Heartbeat.Enabled:
		return "сбор выключен в Focus", "открой приложение, пропущенное догрузится"
	case lacksAccess(app.Heartbeat):
		return phoneAppCause(app, aboutScreen), "доступ выдаётся в Focus, экран «Разрешения»"
	case PhoneSilent(app, in.To, in.PhoneAppSilent):
		return "Focus не на связи", "открой приложение, пропущенное догрузится"
	}
	return "данные ещё не дошли", ""
}
