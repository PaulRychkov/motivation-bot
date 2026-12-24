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
		"settings_pages":["com.oplus.battery/.StartupAppListActivity"],"opened_pages":{"autostart":"com.android.settings/.applications.InstalledAppDetails"},
		"diagnostics":{"band":{"attempts":[{"at":"2026-12-12T06:10:00Z","window":"wake","result":"delivered"}]}}}`))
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
	if !strings.Contains(string(hb.Diagnostics), `"window":"wake"`) {
		t.Errorf("сведения для разбора потеряны: %s", hb.Diagnostics)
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
	night := PhoneAppCheck{ID: "night", Title: "Работа ночью", State: PhoneCheckMissing, Detail: "прерывалась: ночью 12.12 02:10 телефон остановил сбор", Required: true}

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
			texts: []string{"Телефон прерывал сбор в фоне: ночью 12.12 02:10 телефон остановил сбор."}, wantNext: true, missing: "night",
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

const (
	autostartFix = "• Настройки → Приложения → Focus → Использование батареи: «Разрешить автозапуск» и «Разрешить фоновую активность» включены."
	nightFix     = "• Настройки → Батарея → Дополнительные настройки: «Оптимизация в режиме сна» выключена."
	silentFacts  = "Приложение на телефоне не выходило на связь с 01:35 (1 ч 01 мин). Пока оно молчит, бот не видит экран, сон и тренировки."
	stoppedAgain = "Скорее всего, телефон остановил Focus: так уже было. Открой его: сбор продолжится и догонит пропущенное."
	maybeStopped = "Возможно, телефон остановил Focus. Открой его: сбор продолжится и догонит пропущенное."
	repeatHint   = "Чтобы не повторилось, проверь на телефоне:"
)

func switchCheck(id, title, state string) PhoneAppCheck {
	return PhoneAppCheck{ID: id, Title: title, State: state, Required: true}
}

func autostartIs(state string) PhoneAppCheck {
	return switchCheck("autostart", "Работа без остановок", state)
}

func nightIs(state string) PhoneAppCheck {
	return switchCheck("night", "Работа ночью", state)
}

func stoppedByCleanup(c PhoneAppCheck) PhoneAppCheck {
	c.State, c.Cause = PhoneCheckMissing, "cleanup"
	return c
}

func waitingFor(c PhoneAppCheck) PhoneAppCheck {
	c.Waiting = true
	return c
}

func TestPhoneStopsAreNotCalledMissingAccess(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	st := heartbeatState(now.Add(-5*time.Minute), true, autostartIs(PhoneCheckMissing), nightIs(PhoneCheckMissing))
	if got := PhoneAppIssue(st, now, time.Hour, loc); got != "телефон прерывал сбор в фоне" {
		t.Errorf("строка отчёта: %q", got)
	}
	if got := phoneAppCause(st, aboutScreen); got != "телефон прерывал сбор в фоне" {
		t.Errorf("причина: %q", got)
	}
	if reason, remedy := phoneBlindness(DayReportInput{PhoneApp: st, To: now, PhoneAppSilent: time.Hour}); strings.Contains(reason+remedy, "доступ") {
		t.Errorf("остановка названа нехваткой доступа: %q, %q", reason, remedy)
	}
	st.Heartbeat.Checks = append(st.Heartbeat.Checks, PhoneAppCheck{ID: "usage", Title: "Доступ к истории использования", State: PhoneCheckMissing, Required: true})
	if got := PhoneAppIssue(st, now, time.Hour, loc); got != "нет разрешений: Доступ к истории использования; телефон прерывал сбор в фоне" {
		t.Errorf("строка отчёта с доступом: %q", got)
	}
}

func withHeartbeat(st *PhoneAppState, change func(hb *PhoneAppHeartbeat)) *PhoneAppState {
	change(&st.Heartbeat)
	return st
}

func TestPhoneAppNoticesNameCauseAndFix(t *testing.T) {
	loc := time.FixedZone("UTC+5", 5*3600)
	silent := 60 * time.Minute
	silenceFrom := time.Date(2026, 12, 21, 20, 35, 20, 0, time.UTC)
	silenceNow := time.Date(2026, 12, 21, 21, 36, 30, 0, time.UTC)
	backAt := time.Date(2026, 12, 22, 6, 17, 0, 0, time.UTC)
	backNow := backAt.Add(time.Minute)
	told := silenceNow
	killed := PhoneAppExit{At: "2026-12-21T20:36:12.345Z", Reason: "остановлено системой", Text: "остановлено системой, [UNKNOWN] o-kill(2)"}
	crashed := PhoneAppExit{At: "2026-12-21T20:36:12Z", Reason: "сбой", Text: "сбой, java.lang.IllegalStateException"}
	longAgo := PhoneAppExit{At: "2026-12-20T10:00:00Z", Reason: "остановлено системой", Text: "остановлено системой, [UNKNOWN] o-kill(2)"}
	caught := func(pending int) func(hb *PhoneAppHeartbeat) {
		return func(hb *PhoneAppHeartbeat) {
			hb.Collected = map[string]string{"events": "2026-12-22T06:16:50Z"}
			hb.Delivered = map[string]string{"phone.activity.events": "2026-12-22T06:16:55Z"}
			hb.Pending = pending
		}
	}
	exits := func(list ...PhoneAppExit) func(hb *PhoneAppHeartbeat) {
		return func(hb *PhoneAppHeartbeat) { hb.Exits = list }
	}
	both := func(changes ...func(hb *PhoneAppHeartbeat)) func(hb *PhoneAppHeartbeat) {
		return func(hb *PhoneAppHeartbeat) {
			for _, change := range changes {
				change(hb)
			}
		}
	}
	silenceAlerts := PhoneAppAlerts{SilentSince: &silenceFrom, SilentSent: &told}
	otherDayFrom := time.Date(2026, 12, 21, 16, 50, 0, 0, time.UTC)
	otherDayAlerts := PhoneAppAlerts{SilentSince: &otherDayFrom, SilentSent: &told}
	otherDayExit := PhoneAppExit{At: "2026-12-21T17:00:00Z", Reason: "остановлено системой", Text: "остановлено системой, [UNKNOWN] o-kill(2)"}

	tests := []struct {
		name      string
		now       time.Time
		st        *PhoneAppState
		alerts    PhoneAppAlerts
		want      []string
		silentSet bool
		missing   string
		notices   int
	}{
		{
			name: "молчит, автозапуск не работает", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckMissing), nightIs(PhoneCheckOK)),
			want:      []string{silentFacts + "\n" + stoppedAgain + "\n" + repeatHint + "\n" + autostartFix},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, раньше его остановила очистка недавних", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, stoppedByCleanup(autostartIs("")), nightIs(PhoneCheckOK)),
			want:      []string{silentFacts + "\n" + stoppedAgain + "\n" + repeatHint + "\n• Список недавних приложений → меню карточки Focus: замок включён, тогда очистка его не тронет."},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, настройки в порядке", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckOK), nightIs(PhoneCheckOK)),
			want:      []string{silentFacts + " Открой приложение Focus на телефоне: если сбор остановлен, там видно, какого разрешения не хватает, а в журнале работы — что случилось."},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, в сигнале нет проверок", now: silenceNow,
			st:        heartbeatState(silenceFrom, true),
			want:      []string{silentFacts + " Открой приложение Focus на телефоне: если сбор остановлен, там видно, какого разрешения не хватает, а в журнале работы — что случилось."},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, ночная оптимизация мешает", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckOK), nightIs(PhoneCheckMissing)),
			want:      []string{silentFacts + "\n" + stoppedAgain + "\n" + repeatHint + "\n" + nightFix},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, мешают обе настройки", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckMissing), nightIs(PhoneCheckMissing)),
			want:      []string{silentFacts + "\n" + stoppedAgain + "\n" + repeatHint + "\n" + autostartFix + "\n" + nightFix},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, автозапуск не проверен", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckUnknown)),
			want:      []string{silentFacts + "\n" + maybeStopped + "\n" + repeatHint + "\n" + autostartFix},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, настройки открывали, Focus проверяет себя сам — о настройках ни слова", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, waitingFor(autostartIs(PhoneCheckUnknown)), waitingFor(nightIs(PhoneCheckUnknown))),
			want:      []string{silentFacts + " Открой приложение Focus на телефоне: если сбор остановлен, там видно, какого разрешения не хватает, а в журнале работы — что случилось."},
			silentSet: true, notices: 1,
		},
		{
			name: "молчит, доказана одна настройка, другая не проверена", now: silenceNow,
			st:        heartbeatState(silenceFrom, true, autostartIs(PhoneCheckMissing), nightIs(PhoneCheckUnknown)),
			want:      []string{silentFacts + "\n" + stoppedAgain + "\n" + repeatHint + "\n" + autostartFix},
			silentSet: true, notices: 1,
		},
		{
			name: "вернулось после остановки системой", now: backNow, alerts: silenceAlerts,
			st: withHeartbeat(heartbeatState(backAt, true, autostartIs(PhoneCheckMissing), nightIs(PhoneCheckMissing)),
				both(exits(killed), caught(0))),
			want: []string{"Приложение на телефоне снова на связи, молчало с 01:35. Телефон остановил Focus в 01:36 и не давал ему запуститься 9 ч 40 мин. Пропущенное за это время догнано.\n" +
				repeatHint + "\n" + autostartFix + "\n" + nightFix},
			missing: "autostart,night", notices: 2,
		},
		{
			name: "вернулось, об автозапуске уже говорили", now: backNow,
			alerts: PhoneAppAlerts{SilentSince: &silenceFrom, SilentSent: &told, Missing: []string{"autostart"}},
			st: withHeartbeat(heartbeatState(backAt, true, autostartIs(PhoneCheckMissing)),
				both(exits(killed), caught(0))),
			want: []string{"Приложение на телефоне снова на связи, молчало с 01:35. Телефон остановил Focus в 01:36 и не давал ему запуститься 9 ч 40 мин. Пропущенное за это время догнано.\n" +
				repeatHint + "\n" + autostartFix},
			missing: "autostart", notices: 1,
		},
		{
			name: "вернулось без записи выхода", now: backNow, alerts: silenceAlerts,
			st:      heartbeatState(backAt, true, autostartIs(PhoneCheckOK), nightIs(PhoneCheckOK)),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35."},
			notices: 1,
		},
		{
			name: "запись выхода до молчания не в счёт", now: backNow, alerts: silenceAlerts,
			st:      withHeartbeat(heartbeatState(backAt, true), exits(longAgo)),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35."},
			notices: 1,
		},
		{
			name: "вернулось, автозапуск не проверен — без настроек", now: backNow, alerts: silenceAlerts,
			st:      withHeartbeat(heartbeatState(backAt, true, autostartIs(PhoneCheckUnknown)), exits(killed)),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35. Телефон остановил Focus в 01:36 и не давал ему запуститься 9 ч 40 мин."},
			notices: 1,
		},
		{
			name: "вернулось после сбоя", now: backNow, alerts: silenceAlerts,
			st:      withHeartbeat(heartbeatState(backAt, true), exits(crashed)),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35. Focus упал в 01:36 и не работал 9 ч 40 мин."},
			notices: 1,
		},
		{
			name: "очередь не пуста — «догнано» не говорим", now: backNow, alerts: silenceAlerts,
			st:      withHeartbeat(heartbeatState(backAt, true), both(exits(killed), caught(4))),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35. Телефон остановил Focus в 01:36 и не давал ему запуститься 9 ч 40 мин."},
			notices: 1,
		},
		{
			name: "данные собраны до молчания — «догнано» не говорим", now: backNow, alerts: silenceAlerts,
			st: withHeartbeat(heartbeatState(backAt, true), func(hb *PhoneAppHeartbeat) {
				hb.Collected = map[string]string{"events": "2026-12-21T20:35:00Z"}
				hb.Delivered = map[string]string{"phone.activity.events": "2026-12-21T20:35:05Z"}
			}),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 01:35."},
			notices: 1,
		},
		{
			name: "остановка накануне называется с датой", now: backNow, alerts: otherDayAlerts,
			st:      withHeartbeat(heartbeatState(backAt, true), exits(otherDayExit)),
			want:    []string{"Приложение на телефоне снова на связи, молчало с 21.12 21:50. Телефон остановил Focus 21.12 в 22:00 и не давал ему запуститься 13 ч 17 мин."},
			notices: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notices := PhoneAppNotices(tt.st, tt.alerts, tt.now, silent, loc)
			var texts []string
			for _, n := range notices {
				if n.Text != "" {
					texts = append(texts, n.Text)
				}
			}
			if strings.Join(texts, "\n---\n") != strings.Join(tt.want, "\n---\n") {
				t.Fatalf("сообщения:\n%q\nожидалось:\n%q", texts, tt.want)
			}
			if tt.notices == 0 {
				tt.notices = len(tt.want)
			}
			if len(notices) != tt.notices {
				t.Fatalf("уведомлений %d, ожидалось %d", len(notices), tt.notices)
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
