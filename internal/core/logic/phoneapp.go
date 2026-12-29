package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Check states the phone app reports for each permission or setting it depends on.
const (
	PhoneCheckOK      = "ok"
	PhoneCheckMissing = "missing"
	PhoneCheckWarn    = "warn"
	PhoneCheckUnknown = "unknown"
)

// PhoneAppCheck is one permission or setting of the phone app with its live state.
type PhoneAppCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
	Required bool   `json:"required"`
	Waiting  bool   `json:"waiting,omitempty"`
	Cause    string `json:"cause,omitempty"`
}

// Health reports whether the check is about Health Connect, so the band data depends on it.
func (c PhoneAppCheck) Health() bool { return strings.HasPrefix(c.ID, "health") || c.ID == "band_sync" }

func (c PhoneAppCheck) Behaviour() bool { return c.ID == "autostart" || c.ID == "night" }

type PhoneAppExit struct {
	At         string `json:"at"`
	Reason     string `json:"reason"`
	Text       string `json:"text"`
	Importance int    `json:"importance"`
}

type PhoneAppLine struct {
	At    string `json:"t"`
	Level string `json:"level"`
	Area  string `json:"area"`
	Text  string `json:"msg"`
}

// PhoneAppHeartbeat is what the phone app sends after every collection run.
type PhoneAppHeartbeat struct {
	DeviceID       string            `json:"device_id"`
	ChatID         int64             `json:"chat_id"`
	SentAt         time.Time         `json:"sent_at"`
	AppVersion     string            `json:"app_version"`
	VersionCode    int64             `json:"version_code"`
	Trigger        string            `json:"trigger"`
	Enabled        bool              `json:"enabled"`
	ServiceRunning bool              `json:"service_running"`
	AndroidSDK     int               `json:"android_sdk"`
	Model          string            `json:"model"`
	Checks         []PhoneAppCheck   `json:"checks"`
	Collected      map[string]string `json:"collected"`
	Delivered      map[string]string `json:"delivered"`
	Pending        int               `json:"pending"`
	LastError      string            `json:"last_error"`
	LastErrorAt    string            `json:"last_error_at"`
	Exits          []PhoneAppExit    `json:"exits,omitempty"`
	Journal        []PhoneAppLine    `json:"journal,omitempty"`
	SettingsPages  []string          `json:"settings_pages,omitempty"`
	OpenedPages    map[string]string `json:"opened_pages,omitempty"`
	Diagnostics    json.RawMessage   `json:"diagnostics,omitempty"`
}

func (h PhoneAppHeartbeat) LastExit() string {
	if len(h.Exits) == 0 {
		return ""
	}
	return h.Exits[0].At + " " + h.Exits[0].Text
}

// PhoneAppState is the last heartbeat with the time the bot received it.
type PhoneAppState struct {
	Heartbeat  PhoneAppHeartbeat `json:"heartbeat"`
	ReceivedAt time.Time         `json:"received_at"`
	Arrived    []HealthSession   `json:"-"`
	Chat       *PhoneChatState   `json:"chat,omitempty"`
}

// PhoneAppAlerts remembers what the user was already told, so a problem is reported once.
type PhoneAppAlerts struct {
	SilentSince *time.Time `json:"silent_since,omitempty"`
	SilentSent  *time.Time `json:"silent_sent,omitempty"`
	Missing     []string   `json:"missing,omitempty"`
}

// stateChecks are about the service and the bot link themselves: silence covers them.
var stateChecks = map[string]bool{"service": true, "server": true}

// ParsePhoneAppHeartbeat reads the heartbeat payload and checks that it names a chat.
func ParsePhoneAppHeartbeat(data json.RawMessage) (PhoneAppHeartbeat, error) {
	var hb PhoneAppHeartbeat
	if len(data) == 0 {
		return hb, fmt.Errorf("пустой сигнал приложения")
	}
	if err := json.Unmarshal(data, &hb); err != nil {
		return hb, fmt.Errorf("невалидный сигнал приложения: %w", err)
	}
	if hb.ChatID == 0 {
		return hb, fmt.Errorf("в сигнале приложения нет chat_id")
	}
	return hb, nil
}

// MissingRequired lists the required permissions the app reports as not granted, in a stable order.
func (h PhoneAppHeartbeat) MissingRequired() []PhoneAppCheck {
	var out []PhoneAppCheck
	for _, c := range h.Checks {
		if c.Required && c.State == PhoneCheckMissing && !stateChecks[c.ID] {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PhoneAppNotice is a message about the phone app for the user, and the alert state to keep once
// it is sent.
type PhoneAppNotice struct {
	Text string
	Next PhoneAppAlerts
}

// PhoneAppNotices decides what to tell the user about the phone app now: that it went silent, that
// it lost a required permission, or that it is back after a silence it was warned about. Nothing is
// said before the first contact or while collection is turned off in the app.
func PhoneAppNotices(st *PhoneAppState, alerts PhoneAppAlerts, now time.Time, silentAfter time.Duration, loc *time.Location) []PhoneAppNotice {
	if st == nil || st.ReceivedAt.IsZero() {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	var out []PhoneAppNotice
	cur := alerts
	if !st.Heartbeat.Enabled {
		if cur.SilentSent != nil || len(cur.Missing) > 0 {
			return []PhoneAppNotice{{Next: PhoneAppAlerts{}}}
		}
		return nil
	}
	silent := silentAfter > 0 && now.Sub(st.ReceivedAt) > silentAfter
	told := map[string]bool{}
	for _, id := range cur.Missing {
		told[id] = true
	}
	switch {
	case silent && cur.SilentSent == nil:
		since := st.ReceivedAt
		next := cur
		next.SilentSince = &since
		sent := now
		next.SilentSent = &sent
		out = append(out, PhoneAppNotice{Text: silentText(st, now, loc), Next: next})
		cur = next
	case !silent && cur.SilentSent != nil:
		next := cur
		next.SilentSince, next.SilentSent = nil, nil
		text, covered := recoveryText(st, cur.SilentSince, now, loc)
		for _, id := range covered {
			told[id] = true
		}
		out = append(out, PhoneAppNotice{Text: text, Next: next})
		cur = next
	}
	if silent {
		return out
	}
	missing := st.Heartbeat.MissingRequired()
	ids := make([]string, 0, len(missing))
	var fresh []PhoneAppCheck
	for _, c := range missing {
		ids = append(ids, c.ID)
		if !told[c.ID] {
			fresh = append(fresh, c)
		}
	}
	if len(fresh) > 0 {
		next := cur
		next.Missing = ids
		out = append(out, PhoneAppNotice{Text: missingText(fresh), Next: next})
	} else if !sameIDs(cur.Missing, ids) {
		next := cur
		next.Missing = ids
		out = append(out, PhoneAppNotice{Next: next})
	}
	return out
}

func silentText(st *PhoneAppState, now time.Time, loc *time.Location) string {
	mins := int(now.Sub(st.ReceivedAt).Minutes())
	facts := fmt.Sprintf("Приложение на телефоне не выходило на связь с %s (%s). Пока оно молчит, бот не видит экран, сон и тренировки.",
		clockText(st.ReceivedAt, now, loc), DurationText(mins))
	if st.Chat != nil {
		facts = fmt.Sprintf("Focus на телефоне не выходил на связь с %s (%s). %s",
			clockText(st.ReceivedAt, now, loc), DurationText(mins), st.Chat.whileFocusIsSilent())
	}
	if cause := silenceCause(st.Heartbeat); cause != "" {
		return facts + "\n" + cause
	}
	return facts + " Открой приложение Focus на телефоне: если сбор остановлен, там видно, какого разрешения не хватает, а в журнале работы — что случилось."
}

const stoppedInBackground = "телефон прерывал сбор в фоне"

func splitMissing(missing []PhoneAppCheck) (access, stops []PhoneAppCheck) {
	for _, c := range missing {
		if c.Behaviour() {
			stops = append(stops, c)
		} else {
			access = append(access, c)
		}
	}
	return access, stops
}

func checkTitles(checks []PhoneAppCheck) string {
	titles := make([]string, 0, len(checks))
	for _, c := range checks {
		titles = append(titles, c.Title)
	}
	return strings.Join(titles, ", ")
}

func withoutStateWord(detail string) string {
	if _, rest, found := strings.Cut(detail, ": "); found {
		return rest
	}
	return detail
}

func missingText(fresh []PhoneAppCheck) string {
	access, stops := splitMissing(fresh)
	var said []string
	if len(access) > 0 {
		parts := make([]string, 0, len(access))
		for _, c := range access {
			part := c.Title
			if c.Detail != "" {
				part += " — " + c.Detail
			}
			parts = append(parts, part)
		}
		said = append(said, "Приложение на телефоне потеряло доступ: "+strings.Join(parts, "; ")+". "+permissionsHint)
	}
	if len(stops) > 0 {
		parts := make([]string, 0, len(stops))
		for _, c := range stops {
			parts = append(parts, strings.TrimRight(withoutStateWord(firstString(c.Detail, c.Title)), "."))
		}
		said = append(said, "Телефон прерывал сбор в фоне: "+strings.Join(parts, "; ")+".")
	}
	return strings.Join(said, " ")
}

const permissionsHint = "Открой Focus на телефоне, экран «Разрешения»: кнопки у каждой строки ведут в нужные настройки."

func clockText(at, now time.Time, loc *time.Location) string {
	at, now = at.In(loc), now.In(loc)
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return at.Format("15:04")
	}
	return at.Format("02.01 15:04")
}

func sameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// PhoneAppIssue is a line for the day report about the phone app: missing permissions, collection
// turned off, or no heartbeat for a while before the end of the report. Empty when all is well or
// nothing ever came from it.
func PhoneAppIssue(st *PhoneAppState, to time.Time, silentAfter time.Duration, loc *time.Location) string {
	if st == nil || st.ReceivedAt.IsZero() {
		return ""
	}
	if loc == nil {
		loc = time.UTC
	}
	var parts []string
	if !st.Heartbeat.Enabled {
		parts = append(parts, "сбор выключен в приложении с "+clockText(st.ReceivedAt, to, loc))
	} else if silentAfter > 0 && to.Sub(st.ReceivedAt) > silentAfter {
		parts = append(parts, "не на связи с "+clockText(st.ReceivedAt, to, loc))
	}
	access, stops := splitMissing(st.Heartbeat.MissingRequired())
	if len(access) > 0 {
		parts = append(parts, "нет разрешений: "+checkTitles(access))
	}
	if len(stops) > 0 {
		parts = append(parts, stoppedInBackground)
	}
	return strings.Join(parts, "; ")
}

func aboutScreen(c PhoneAppCheck) bool { return !c.Health() }

func aboutHealth(c PhoneAppCheck) bool { return c.Health() && !strings.Contains(c.ID, "body") }

func aboutSleep(c PhoneAppCheck) bool {
	return aboutHealth(c) && !strings.Contains(c.ID, "workout") && !strings.Contains(c.ID, "exercise")
}

// phoneAppCause names why the phone or band data is missing when the app reports it: a permission
// that is not granted, or the band app writing nothing into Health Connect.
func phoneAppCause(st *PhoneAppState, about func(PhoneAppCheck) bool) string {
	if st == nil || st.ReceivedAt.IsZero() || st.takenOverByChat() {
		return ""
	}
	if !st.Heartbeat.Enabled {
		return "сбор выключен в приложении"
	}
	var missing []PhoneAppCheck
	for _, c := range st.Heartbeat.MissingRequired() {
		if about(c) {
			missing = append(missing, c)
		}
	}
	access, stops := splitMissing(missing)
	if len(access) > 0 {
		return "в приложении нет разрешения: " + checkTitles(access)
	}
	if len(stops) > 0 {
		return stoppedInBackground
	}
	var notes []string
	for _, c := range st.Heartbeat.Checks {
		if c.Health() && about(c) && c.State == PhoneCheckWarn {
			notes = append(notes, strings.TrimRight(firstString(c.Detail, c.Title), "."))
		}
	}
	return strings.Join(notes, "; ")
}

// PhoneSilent reports whether nothing came from the phone for longer than silentAfter.
func PhoneSilent(st *PhoneAppState, now time.Time, silentAfter time.Duration) bool {
	if st.Contact().IsZero() {
		return true
	}
	return silentAfter > 0 && now.Sub(st.Contact()) > silentAfter
}
