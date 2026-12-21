package logic

import (
	"strings"
	"testing"
	"time"
)

func heartbeatState(received time.Time, enabled bool, checks ...PhoneAppCheck) *PhoneAppState {
	return &PhoneAppState{Heartbeat: PhoneAppHeartbeat{ChatID: 1, Enabled: enabled, Checks: checks}, ReceivedAt: received}
}

func TestParsePhoneAppHeartbeat(t *testing.T) {
	hb, err := ParsePhoneAppHeartbeat([]byte(`{"chat_id":5,"app_version":"1.0.12","enabled":true,"checks":[
		{"id":"usage","title":"История","state":"missing","required":true},
		{"id":"service","title":"Сбор","state":"missing","required":true},
		{"id":"alarms","title":"Будильники","state":"warn","required":false},
		{"id":"health_sleep","title":"Сон","state":"missing","required":true}],
		"delivered":{"phone.usage.snapshot":"2026-12-12T10:00:00Z"},
		"settings_pages":["com.oplus.battery/.StartupAppListActivity"],"opened_pages":{"autostart":"com.android.settings/.applications.InstalledAppDetails"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range hb.MissingRequired() {
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, ",") != "health_sleep,usage" {
		t.Errorf("обязательные без доступа: %v", ids)
	}
	if hb.Delivered["phone.usage.snapshot"] == "" {
		t.Error("время доставки не прочитано")
	}
	if len(hb.SettingsPages) != 1 || hb.OpenedPages["autostart"] == "" {
		t.Errorf("страницы настроек телефона потеряны: %v %v", hb.SettingsPages, hb.OpenedPages)
	}
	if _, err := ParsePhoneAppHeartbeat([]byte(`{"enabled":true}`)); err == nil {
		t.Error("сигнал без chat_id должен отклоняться")
	}
}

func TestPhoneAppNotices(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	silent := 60 * time.Minute
	sent := now.Add(-30 * time.Minute)
	since := now.Add(-3 * time.Hour)
	usage := PhoneAppCheck{ID: "usage", Title: "Доступ к истории использования", State: PhoneCheckMissing, Detail: "без него нет экрана", Required: true}
	sleep := PhoneAppCheck{ID: "health_sleep", Title: "Health Connect: сон", State: PhoneCheckMissing, Required: true}
	night := PhoneAppCheck{ID: "night", Title: "Ночная оптимизация батареи", State: PhoneCheckMissing, Detail: "ночью телефон остановил сбор", Required: true}

	tests := []struct {
		name      string
		st        *PhoneAppState
		alerts    PhoneAppAlerts
		texts     []string
		wantNext  bool
		silentSet bool
		missing   string
	}{
		{name: "сигналов не было", st: nil},
		{name: "всё в порядке", st: heartbeatState(now.Add(-5*time.Minute), true)},
		{
			name: "замолчало", st: heartbeatState(now.Add(-90*time.Minute), true, usage),
			texts: []string{"не выходило на связь с 13:30 (1 ч 30 мин)"}, wantNext: true, silentSet: true,
		},
		{
			name: "о молчании уже сказали", st: heartbeatState(now.Add(-3*time.Hour), true),
			alerts: PhoneAppAlerts{SilentSince: &since, SilentSent: &sent},
		},
		{
			name: "снова на связи", st: heartbeatState(now.Add(-2*time.Minute), true),
			alerts: PhoneAppAlerts{SilentSince: &since, SilentSent: &sent},
			texts:  []string{"снова на связи, молчало с 12:00"}, wantNext: true,
		},
		{
			name: "потеряло разрешение", st: heartbeatState(now.Add(-2*time.Minute), true, usage, sleep),
			texts: []string{"потеряло доступ: Health Connect: сон; Доступ к истории использования — без него нет экрана"}, wantNext: true,
			missing: "health_sleep,usage",
		},
		{
			name: "настройка телефона — не потерянный доступ", st: heartbeatState(now.Add(-2*time.Minute), true, night),
			texts: []string{"Настройки телефона мешают сбору: Ночная оптимизация батареи — ночью телефон остановил сбор. Открой Focus на телефоне, экран «Разрешения»"}, wantNext: true, missing: "night",
		},
		{
			name: "о разрешении уже сказали", st: heartbeatState(now.Add(-2*time.Minute), true, usage),
			alerts: PhoneAppAlerts{Missing: []string{"usage"}},
		},
		{
			name: "разрешение вернули", st: heartbeatState(now.Add(-2*time.Minute), true),
			alerts: PhoneAppAlerts{Missing: []string{"usage"}}, wantNext: true,
		},
		{
			name: "сбор выключен в приложении", st: heartbeatState(now.Add(-5*time.Hour), false, usage),
		},
		{
			name: "выключили после предупреждения", st: heartbeatState(now.Add(-5*time.Hour), false),
			alerts: PhoneAppAlerts{SilentSince: &since, SilentSent: &sent}, wantNext: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notices := PhoneAppNotices(tt.st, tt.alerts, now, silent, loc)
			var texts []string
			for _, n := range notices {
				if n.Text != "" {
					texts = append(texts, n.Text)
				}
			}
			if len(texts) != len(tt.texts) {
				t.Fatalf("сообщения: %q, ожидалось %q", texts, tt.texts)
			}
			for i, want := range tt.texts {
				if !strings.Contains(texts[i], want) {
					t.Errorf("сообщение %q не содержит %q", texts[i], want)
				}
			}
			if (len(notices) > 0) != tt.wantNext {
				t.Fatalf("новое состояние: %v, ожидалось %v", len(notices) > 0, tt.wantNext)
			}
			if len(notices) == 0 {
				return
			}
			next := notices[len(notices)-1].Next
			if (next.SilentSent != nil) != tt.silentSet {
				t.Errorf("отметка о молчании: %v", next.SilentSent)
			}
			if strings.Join(next.Missing, ",") != tt.missing {
				t.Errorf("отмеченные разрешения: %v, ожидалось %q", next.Missing, tt.missing)
			}
		})
	}
}

func TestPhoneAppInDayReportSources(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	to := time.Date(2026, 12, 12, 17, 0, 0, 0, time.UTC)
	st := heartbeatState(to.Add(-3*time.Hour), true,
		PhoneAppCheck{ID: "health_sleep", Title: "Health Connect: сон", State: PhoneCheckMissing, Required: true},
		PhoneAppCheck{ID: "usage", Title: "Доступ к истории использования", State: PhoneCheckMissing, Required: true})
	r := BuildDayReport(DayReportInput{Date: "2026-12-12", Location: loc, From: to.Add(-13 * time.Hour), To: to,
		HealthOK: true, PhoneApp: st, PhoneAppSilent: time.Hour})
	if r.PhoneApp != "не на связи с 19:00; нет разрешений: Health Connect: сон, Доступ к истории использования" {
		t.Errorf("строка о приложении: %q", r.PhoneApp)
	}
	notes := map[string]string{}
	for _, s := range r.Missing() {
		notes[s.Name] = s.Note
	}
	if !strings.HasSuffix(notes["телефон"], ", в приложении нет разрешения: Доступ к истории использования") {
		t.Errorf("телефон: %q", notes["телефон"])
	}
	if !strings.HasSuffix(notes["браслет"], ", в приложении нет разрешения: Health Connect: сон") {
		t.Errorf("браслет: %q", notes["браслет"])
	}
	if text := RenderDayReport(r); !strings.Contains(text, "• телефон весь день и сон за ночь — в приложении нет разрешения: Доступ к истории использования") {
		t.Errorf("нет строки о приложении в тексте:\n%s", text)
	}
	if PhoneAppIssue(heartbeatState(to.Add(-10*time.Minute), true), to, time.Hour, loc) != "" {
		t.Error("исправное приложение не должно попадать в отчёт")
	}
}
