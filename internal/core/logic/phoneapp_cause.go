package logic

import (
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	phoneClockSkew  = time.Minute
	phoneEventsKind = "events"

	phoneCauseCleanup = "cleanup"

	keptCollecting = "Focus в это время работал, но не мог отправить данные: не было связи с сервером."

	settingsToCheck = "Чтобы не повторилось, проверь на телефоне:"
	recentsLock     = "Список недавних приложений → меню карточки Focus: замок включён, тогда очистка его не тронет"
)

type phoneSwitch struct {
	checkID string
	path    string
}

var phoneSwitches = []phoneSwitch{
	{
		checkID: "autostart",
		path:    "Настройки → Приложения → Focus → Использование батареи: «Разрешить автозапуск» и «Разрешить фоновую активность» включены",
	},
	{
		checkID: "night",
		path:    "Настройки → Батарея → Дополнительные настройки: «Оптимизация в режиме сна» выключена",
	},
}

func (s phoneSwitch) line() string { return "• " + s.path + "." }

func findCheck(hb PhoneAppHeartbeat, id string) PhoneAppCheck {
	for _, c := range hb.Checks {
		if c.ID == id {
			return c
		}
	}
	return PhoneAppCheck{}
}

func stoppedBefore(c PhoneAppCheck) bool {
	return c.State == PhoneCheckMissing || c.State == PhoneCheckWarn
}

func neverSettled(c PhoneAppCheck) bool { return c.State == PhoneCheckUnknown && !c.Waiting }

func switchesWhere(hb PhoneAppHeartbeat, match func(c PhoneAppCheck) bool) []phoneSwitch {
	var out []phoneSwitch
	for _, s := range phoneSwitches {
		c := findCheck(hb, s.checkID)
		if !match(c) {
			continue
		}
		if c.Cause == phoneCauseCleanup {
			s.path = recentsLock
		}
		out = append(out, s)
	}
	return out
}

func switchLines(switches []phoneSwitch) []string {
	lines := make([]string, 0, len(switches))
	for _, s := range switches {
		lines = append(lines, s.line())
	}
	return lines
}

func switchIDs(switches []phoneSwitch) []string {
	ids := make([]string, 0, len(switches))
	for _, s := range switches {
		ids = append(ids, s.checkID)
	}
	return ids
}

func silenceCause(hb PhoneAppHeartbeat) string {
	lead := "Скорее всего, телефон остановил Focus: так уже было."
	suspects := switchesWhere(hb, stoppedBefore)
	if len(suspects) == 0 {
		lead = "Возможно, телефон остановил Focus."
		suspects = switchesWhere(hb, neverSettled)
	}
	if len(suspects) == 0 {
		return ""
	}
	lines := append([]string{lead + " Открой его: сбор продолжится и догонит пропущенное.", settingsToCheck}, switchLines(suspects)...)
	return strings.Join(lines, "\n")
}

type exitKind struct {
	what string
	then string
}

var exitKinds = []struct {
	markers []string
	kind    exitKind
}{
	{
		markers: []string{"остановлено системой", "o-kill", "убито сигналом", "нехватка памяти", "заморозка", "слишком много ресурсов"},
		kind:    exitKind{what: "Телефон остановил Focus", then: "не давал ему запуститься"},
	},
	{markers: []string{"сбой"}, kind: exitKind{what: "Focus упал", then: "не работал"}},
	{markers: []string{"не отвечало"}, kind: exitKind{what: "Focus завис", then: "не работал"}},
}

var otherExit = exitKind{what: "Focus остановился", then: "не работал"}

func classifyExit(e PhoneAppExit) exitKind {
	described := strings.ToLower(e.Reason + " " + e.Text)
	for _, k := range exitKinds {
		for _, marker := range k.markers {
			if strings.Contains(described, marker) {
				return k.kind
			}
		}
	}
	return otherExit
}

func firstExitBetween(exits []PhoneAppExit, from, to time.Time) (PhoneAppExit, time.Time, bool) {
	var found PhoneAppExit
	var foundAt time.Time
	for _, e := range exits {
		at, err := time.Parse(time.RFC3339, e.At)
		if err != nil || at.Before(from) || at.After(to) {
			continue
		}
		if foundAt.IsZero() || at.Before(foundAt) {
			found, foundAt = e, at
		}
	}
	return found, foundAt, !foundAt.IsZero()
}

func atClause(at, now time.Time, loc *time.Location) string {
	clock := clockText(at, now, loc)
	date, hhmm, dated := strings.Cut(clock, " ")
	if !dated {
		return "в " + clock
	}
	return date + " в " + hhmm
}

func exitSentence(hb PhoneAppHeartbeat, since, back, now time.Time, loc *time.Location) string {
	if tried := phoneTime(hb.LastErrorAt); tried.After(since) {
		since = tried
	}
	exit, at, ok := firstExitBetween(hb.Exits, since.Add(-phoneClockSkew), back.Add(phoneClockSkew))
	if !ok {
		return ""
	}
	kind := classifyExit(exit)
	down := int(back.Sub(at).Minutes())
	return fmt.Sprintf("%s %s и %s %s.", kind.what, atClause(at, now, loc), kind.then, DurationText(down))
}

func phoneTime(value string) time.Time {
	at, _ := time.Parse(time.RFC3339, value)
	return at
}

func caughtUp(hb PhoneAppHeartbeat, since time.Time) bool {
	collected := phoneTime(hb.Collected[phoneEventsKind])
	delivered := phoneTime(hb.Delivered[models.TypePhoneActivityEvents])
	return hb.Pending == 0 && collected.After(since.Add(phoneClockSkew)) && !delivered.Before(collected)
}

func arrivedText(sessions []HealthSession, now time.Time, loc *time.Location) string {
	var parts []string
	for _, s := range sessions {
		switch s.Kind {
		case PhoneSleep:
			parts = append(parts, "сон "+sessionSpan(s, now, loc)+", "+DurationText(sleepLine(s, loc).Minutes))
		case PhoneWorkout:
			parts = append(parts, arrivedWorkout(s, now, loc))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Пришло: " + strings.Join(parts, "; ") + "."
}

func sessionSpan(s HealthSession, now time.Time, loc *time.Location) string {
	end := s.End.In(loc).Format("15:04")
	if s.Start.In(loc).Format("2006-01-02") != s.End.In(loc).Format("2006-01-02") {
		end = clockText(s.End, now, loc)
	}
	return clockText(s.Start, now, loc) + "–" + end
}

func arrivedWorkout(s HealthSession, now time.Time, loc *time.Location) string {
	name := "тренировка"
	if title := ExerciseTitle(s.Exercise); title != name {
		name += " (" + title + ")"
	}
	out := name + " " + sessionSpan(s, now, loc) + ", " + DurationText(workoutLine(s, loc).Minutes)
	if measured := s.Measured.words(); measured != "" {
		out += ", " + measured
	}
	return out
}

func recoveryText(st *PhoneAppState, since *time.Time, now time.Time, loc *time.Location) (string, []string) {
	lead := "Приложение на телефоне снова на связи"
	if since != nil {
		lead += ", молчало с " + clockText(*since, now, loc)
	}
	parts := []string{lead + "."}
	if since != nil {
		if sentence := exitSentence(st.Heartbeat, *since, st.ReceivedAt, now, loc); sentence != "" {
			parts = append(parts, sentence)
		} else if phoneTime(st.Heartbeat.LastErrorAt).After(since.Add(phoneClockSkew)) {
			parts = append(parts, keptCollecting)
		}
		if caughtUp(st.Heartbeat, *since) {
			parts = append(parts, "Пропущенное за это время догнано.")
		}
		if arrived := arrivedText(st.Arrived, now, loc); arrived != "" {
			parts = append(parts, arrived)
		}
	}
	text := strings.Join(parts, " ")
	suspects := switchesWhere(st.Heartbeat, stoppedBefore)
	if len(suspects) == 0 {
		return text, nil
	}
	lines := append([]string{text, settingsToCheck}, switchLines(suspects)...)
	return strings.Join(lines, "\n"), switchIDs(suspects)
}
