package logic

import (
	"time"
)

const (
	phoneMeasuredShare = 0.7
	phoneBlindAfter    = 30 * time.Minute
	bandFreshWithin    = 2 * time.Hour
	laptopSilentAfter  = 2 * time.Hour
	openBandApp        = "открой Mi Fitness, данные подтянутся"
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

func blindLines(in DayReportInput, r DayReport, cover screenCoverage, gap bandGap, loc *time.Location) []BlindLine {
	out := []BlindLine{}
	if !in.TasksOK {
		out = append(out, BlindLine{What: "задачи", Reason: withReason("сервис задач не ответил", in.TasksErr)})
	}
	switch {
	case !in.SessionsOK:
		out = append(out, BlindLine{What: "помидоры", Reason: withReason("сервер помидоров не ответил", in.SessionsErr)})
	case in.PomodoroErr != "":
		out = append(out, BlindLine{What: "план помидоров", Reason: withReason("приложение помидора на ноутбуке не ответило", in.PomodoroErr)})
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
	night := r.Sleep == nil && !gap.tellsNight
	reason, remedy := phoneBlindness(in)
	if phone != "" && night && phoneHoldsBand(in, cover) {
		return append(out, BlindLine{What: phone + " и сон за ночь", Reason: reason, Remedy: remedy})
	}
	if phone != "" {
		out = append(out, BlindLine{What: phone, Reason: reason, Remedy: remedy})
	}
	if night {
		reason, remedy = bandBlindness(in, false, loc)
		out = append(out, BlindLine{What: "сон за ночь", Reason: reason, Remedy: remedy})
	}
	return out
}

func phoneHoldsBand(in DayReportInput, cover screenCoverage) bool {
	return !phoneCarriedBand(in, cover) && in.bandKnownUntil() == nil
}

type bandGap struct {
	line       string
	tellsNight bool
}

func workoutGap(in DayReportInput, r DayReport, cover screenCoverage, loc *time.Location) bandGap {
	if !unknownSport(r.Events) || trainedOnReportDay(in, r) {
		return bandGap{}
	}
	day := "сегодня"
	if !in.DayOpen {
		day = "этот день"
	}
	if in.bandReachesReport() {
		return bandGap{line: "Тренировку за " + day + " браслет не записал (данные по " + clockText(*in.bandKnownUntil(), in.To, loc) + "): если был, напиши, что делал"}
	}
	about := "О тренировке за " + day
	if in.To.Sub(cover.phoneUntil) >= phoneBlindAfter && r.PhoneSummaryAt == "" && phoneHoldsBand(in, cover) {
		since := "телефон за день ничего не передал"
		if cover.phoneUntil.After(in.From) {
			since = "телефон передал данные только по " + clockText(cover.phoneUntil, in.To, loc)
		}
		return bandGap{line: about + " ничего не известно: " + since + ". Напиши, что делал"}
	}
	if r.Sleep == nil {
		about += " и сне за ночь"
	}
	reason, remedy := bandBlindness(in, true, loc)
	next := "Напиши, что делал"
	if remedy != "" {
		next = capitalized(remedy) + ", или напиши, что делал"
	}
	return bandGap{line: about + " ничего не известно: " + reason + ". " + next, tellsNight: r.Sleep == nil}
}

func phoneCarriedBand(in DayReportInput, cover screenCoverage) bool {
	app := in.PhoneApp
	if app == nil {
		return false
	}
	focus := app.Heartbeat.Enabled && !lacksAccess(app.Heartbeat)
	return (focus || app.Chat.readsHealth()) && cover.phoneSees(in.From.Add(workoutSyncGrace))
}

func bandBlindness(in DayReportInput, workout bool, loc *time.Location) (reason, remedy string) {
	app := in.PhoneApp
	openBand := openBandApp
	if app != nil && app.Chat != nil && app.focusOutdated(in.To, in.PhoneAppSilent) {
		switch {
		case !app.Chat.readsHealth():
			return "чату не разрешены сон и тренировки", chatAllowRemedy
		case in.To.Sub(app.Chat.ReceivedAt) >= phoneBlindAfter:
			return "чат на телефоне открывали в " + clockText(app.Chat.ReceivedAt, in.To, loc), chatOpenRemedy
		}
		openBand += ", потом чат"
		app = nil
	}
	switch {
	case app != nil && !app.Heartbeat.Enabled:
		return phoneBlindness(in)
	case app != nil && lacksAccess(app.Heartbeat) && phoneAppCause(app, aboutHealth) != "":
		return phoneAppCause(app, aboutHealth), "доступ выдаётся в Focus, экран «Разрешения»"
	}
	known := in.bandKnownUntil()
	switch {
	case in.BandLastSeen == nil && known == nil:
		return "браслет ещё ничего не передавал", openBand
	case !workout && in.BandLastSeen != nil && in.BandLastSeen.After(in.From):
		return "браслет его не передал", openBand
	case known != nil:
		return "данные браслета есть только по " + known.In(loc).Format("02.01 15:04"), openBand
	}
	return "браслет ничего не передавал с " + in.BandLastSeen.In(loc).Format("02.01 15:04"), openBand
}

func lacksAccess(hb PhoneAppHeartbeat) bool {
	access, _ := splitMissing(hb.MissingRequired())
	return len(access) > 0
}

func phoneBlindness(in DayReportInput) (reason, remedy string) {
	app := in.PhoneApp
	if app != nil && app.Chat != nil && app.focusOutdated(in.To, in.PhoneAppSilent) {
		switch {
		case !app.Chat.readsScreen():
			return "чату не разрешено читать экран", chatAllowRemedy
		case PhoneSilent(app, in.To, in.PhoneAppSilent):
			return "телефон не присылал данных с " + clockText(app.Contact(), in.To, in.Location), chatOpenRemedy
		}
		return "данные ещё не дошли", ""
	}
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
