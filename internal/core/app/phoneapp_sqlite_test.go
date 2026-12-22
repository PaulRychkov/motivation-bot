package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

const quietHeartbeatTail = `"delivered":{"phone.usage.snapshot":"2026-12-12T10:00:00Z"},"pending":0`

func heartbeatEvent(id string, checks string) []byte {
	return heartbeatEventWith(id, checks, quietHeartbeatTail)
}

func heartbeatEventWith(id string, checks string, tail string) []byte {
	return []byte(fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":"phone.app.heartbeat","subject":"PKX110",
		"time":"2026-12-12T10:00:00Z","datacontenttype":"application/json","data":{
		"device_id":"PKX110","chat_id":%d,"app_version":"1.0.12","trigger":"alarm","enabled":true,"service_running":true,
		"checks":[%s],%s}}`, id, testChatID, checks, tail))
}

func sentTexts(s *recordingSender) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for i, topic := range s.topics {
		if topic != kafkax.TopicTgOutgoing {
			continue
		}
		var msg contracts.TgOutgoing
		if json.Unmarshal(s.values[i], &msg) == nil {
			out = append(out, msg.Text)
		}
	}
	return out
}

func TestPhoneAppHeartbeatWarnsOnceOnSQLite(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()

	res, err := a.IngestPhoneUsage(ctx, heartbeatEvent("h1",
		`{"id":"usage","title":"Доступ к истории использования","state":"ok","required":true},
		 {"id":"autostart","title":"Автозапуск","state":"missing","required":true},
		 {"id":"health_sleep","title":"Health Connect: сон","state":"missing","detail":"сна в отчёте не будет","required":true}`))
	if err != nil || res.Status != models.IngestStored {
		t.Fatalf("приём сигнала: %+v %v", res, err)
	}
	st := a.PhoneAppStatus(ctx, testChatID)
	if st == nil || st.Heartbeat.AppVersion != "1.0.12" || st.Heartbeat.DeviceID != "PKX110" {
		t.Fatalf("сигнал не сохранён: %+v", st)
	}
	for _, topic := range sender.topics {
		if topic != kafkax.TopicChatEvents {
			t.Errorf("сигнал не должен уходить в kafka: %v", sender.topics)
		}
	}

	profiles := func() []models.ChatProfile {
		p, err := a.ProfileByChatID(ctx, testChatID)
		if err != nil {
			t.Fatal(err)
		}
		p.QuietStartMin, p.QuietEndMin, p.PausedUntil = nil, nil, nil
		return []models.ChatProfile{p}
	}
	a.checkPhoneApps(ctx, profiles())
	a.checkPhoneApps(ctx, profiles())
	texts := sentTexts(sender)
	if len(texts) != 1 || !strings.Contains(texts[0], "потеряло доступ: Health Connect: сон — сна в отчёте не будет") {
		t.Fatalf("предупреждение о разрешении должно уйти один раз: %q", texts)
	}

	// The app goes silent: the stored heartbeat is three hours old.
	old := *st
	old.ReceivedAt = time.Now().UTC().Add(-3 * time.Hour)
	value, _ := json.Marshal(old)
	if err := a.UpsertNote(ctx, phoneAppKey(testChatID), value, nil); err != nil {
		t.Fatal(err)
	}
	a.checkPhoneApps(ctx, profiles())
	a.checkPhoneApps(ctx, profiles())
	texts = sentTexts(sender)
	if len(texts) != 2 || !strings.Contains(texts[1], "не выходило на связь") {
		t.Fatalf("предупреждение о молчании должно уйти один раз: %q", texts)
	}
	for _, want := range []string{
		"Скорее всего, телефон остановил Focus, потому что ему не разрешён автозапуск.",
		"Автозапуск: Настройки → Приложения → Focus → Использование батареи → включи «Разрешить автозапуск» и «Разрешить фоновую активность».",
		"Открой Focus — сбор продолжится и догонит пропущенное.",
	} {
		if !strings.Contains(texts[1], want) {
			t.Errorf("в сообщении о молчании нет %q:\n%s", want, texts[1])
		}
	}

	back := time.Now().UTC()
	tail := fmt.Sprintf(`"exits":[{"at":%q,"reason":"остановлено системой","text":"остановлено системой, [UNKNOWN] o-kill(2)","importance":400}],
		"collected":{"events":%q},"delivered":{"phone.activity.events":%q},"pending":0`,
		back.Add(-160*time.Minute).Format(time.RFC3339), back.Add(-time.Minute).Format(time.RFC3339), back.Add(-time.Minute).Format(time.RFC3339))
	if _, err := a.IngestPhoneUsage(ctx, heartbeatEventWith("h2",
		`{"id":"autostart","title":"Автозапуск","state":"missing","required":true},
		 {"id":"health_sleep","title":"Health Connect: сон","state":"ok","required":true}`, tail)); err != nil {
		t.Fatal(err)
	}
	a.checkPhoneApps(ctx, profiles())
	texts = sentTexts(sender)
	if len(texts) != 3 || !strings.Contains(texts[2], "снова на связи") {
		t.Fatalf("после молчания должно уйти «снова на связи»: %q", texts)
	}
	for _, want := range []string{
		"Телефон остановил Focus в ",
		" и не давал ему запуститься 2 ч 40 мин.",
		"Пропущенное за это время догнано.",
		"Автозапуск: Настройки → Приложения → Focus",
	} {
		if !strings.Contains(texts[2], want) {
			t.Errorf("в сообщении о возвращении нет %q:\n%s", want, texts[2])
		}
	}
	alerts := a.phoneAppAlerts(ctx, testChatID)
	if alerts.SilentSent != nil || strings.Join(alerts.Missing, ",") != "autostart" {
		t.Errorf("отметка о молчании не сброшена или потеряна отметка об автозапуске: %+v", alerts)
	}
}

func TestPhoneAppWarningWaitsForQuietHoursOnSQLite(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	if _, err := a.IngestPhoneUsage(ctx, heartbeatEvent("h1",
		`{"id":"usage","title":"Доступ к истории использования","state":"missing","required":true}`)); err != nil {
		t.Fatal(err)
	}
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	start, end := 0, 1439
	p.QuietStartMin, p.QuietEndMin, p.PausedUntil = &start, &end, nil
	loc, _ := time.LoadLocation(p.Timezone)
	if !logic.InQuietHours(p.QuietStartMin, p.QuietEndMin, logic.LocalMinutes(time.Now().UTC(), loc)) {
		t.Skip("последняя минута суток: тихие часы в тесте не действуют")
	}
	a.checkPhoneApps(ctx, []models.ChatProfile{p})
	if texts := sentTexts(sender); len(texts) != 0 {
		t.Fatalf("в тихие часы предупреждение ждёт: %q", texts)
	}
	if alerts := a.phoneAppAlerts(ctx, testChatID); len(alerts.Missing) != 0 {
		t.Errorf("неотправленное предупреждение не должно отмечаться: %+v", alerts)
	}

	view, err := a.DayReport(ctx, testChatID, logic.LocalDate(time.Now().UTC(), loc))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(view.Message, "в приложении нет разрешения: Доступ к истории использования") {
		t.Errorf("отчёт о дне не называет причину:\n%s", view.Message)
	}
}

type brokenQueue struct{}

func (brokenQueue) Send(string, string, []byte) error {
	return errors.New("kafka server: Tried to send a message to a replica that is not the leader for some partition")
}

func TestAPhonePacketIsRejectedOnlyWhenThePacketItselfIsBad(t *testing.T) {
	a := sqliteApp(t, "")
	a.Prod = brokenQueue{}
	ctx := context.Background()
	snapshot := `{"specversion":"1.0","id":"s1","source":"phone","type":"phone.usage.snapshot","subject":"PKX110","data":{}}`
	if _, err := a.IngestPhoneUsage(ctx, []byte(snapshot)); !errors.Is(err, models.ErrUnavailable) || errors.Is(err, models.ErrInvalid) {
		t.Fatalf("a queue failure must be retried by the phone, got %v", err)
	}
	for _, bad := range []string{
		`{"id":`,
		`{"specversion":"1.0","source":"phone","type":"phone.usage.snapshot"}`,
		`{"specversion":"1.0","id":"x","source":"laptop","type":"phone.usage.snapshot"}`,
		`{"specversion":"1.0","id":"x","source":"phone","type":"phone.activity.events","data":"not an object"}`,
	} {
		if _, err := a.IngestPhoneUsage(ctx, []byte(bad)); !errors.Is(err, models.ErrInvalid) {
			t.Fatalf("a malformed packet %s must be rejected for good, got %v", bad, err)
		}
	}
}
