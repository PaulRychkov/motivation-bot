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
)

type phoneSwitch struct {
	checkID string
	name    string
	cause   string
	path    string
}

var phoneSwitches = []phoneSwitch{
	{
		checkID: "autostart",
		name:    "Автозапуск",
		cause:   "ему не разрешён автозапуск",
		path:    "Настройки → Приложения → Focus → Использование батареи → включи «Разрешить автозапуск» и «Разрешить фоновую активность»",
	},
	{
		checkID: "night",
		name:    "Ночная оптимизация батареи",
		cause:   "включена оптимизация в режиме сна",
		path:    "Настройки → Батарея → Дополнительные настройки → выключи «Оптимизация в режиме сна»",
	},
}

func (s phoneSwitch) line() string { return s.name + ": " + s.path + "." }

func checkState(hb PhoneAppHeartbeat, id string) string {
	for _, c := range hb.Checks {
		if c.ID == id {
			return c.State
		}
	}
	return ""
}

func provenOff(state string) bool { return state == PhoneCheckMissing || state == PhoneCheckWarn }

func unverified(state string) bool { return state == PhoneCheckUnknown }

func switchesWhere(hb PhoneAppHeartbeat, match func(state string) bool) []phoneSwitch {
	var out []phoneSwitch
	for _, s := range phoneSwitches {
		if match(checkState(hb, s.checkID)) {
			out = append(out, s)
		}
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
	lead := "Скорее всего"
	suspects := switchesWhere(hb, provenOff)
	if len(suspects) == 0 {
		lead = "Возможно"
		suspects = switchesWhere(hb, unverified)
	}
	if len(suspects) == 0 {
		return ""
	}
	causes := make([]string, 0, len(suspects))
	for _, s := range suspects {
		causes = append(causes, s.cause)
	}
	lines := []string{lead + ", телефон остановил Focus, потому что " + strings.Join(causes, " и ") + "."}
	lines = append(lines, switchLines(suspects)...)
	lines = append(lines, "Открой Focus — сбор продолжится и догонит пропущенное.")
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

func recoveryText(st *PhoneAppState, since *time.Time, now time.Time, loc *time.Location) (string, []string) {
	lead := "Приложение на телефоне снова на связи"
	if since != nil {
		lead += ", молчало с " + clockText(*since, now, loc)
	}
	parts := []string{lead + "."}
	if since != nil {
		if sentence := exitSentence(st.Heartbeat, *since, st.ReceivedAt, now, loc); sentence != "" {
			parts = append(parts, sentence)
		}
		if caughtUp(st.Heartbeat, *since) {
			parts = append(parts, "Пропущенное за это время догнано.")
		}
	}
	text := strings.Join(parts, " ")
	off := switchesWhere(st.Heartbeat, provenOff)
	if len(off) == 0 {
		return text, nil
	}
	lines := append([]string{text, "Чтобы не повторилось, поправь настройки телефона:"}, switchLines(off)...)
	return strings.Join(lines, "\n"), switchIDs(off)
}
