package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseActivityBatch(t *testing.T) {
	data := json.RawMessage(`{"device_id":"PKX110","chat_id":1986746872,"timezone":"Asia/Qyzylorda",
		"from":"2026-12-10T05:00:00.000+05:00","to":"2026-12-10T10:00:00.000+05:00","events":[
		{"t":"2026-12-10T06:01:02.345+05:00","kind":"app_resumed","package":"com.google.android.youtube","label":"YouTube","category":"video"},
		{"t":"2026-12-10T06:02:00.000+05:00","kind":"media","package":"com.google.android.youtube","label":"YouTube","state":"playing","title":"Как работает Kafka","artist":"Канал","album":"","duration_ms":600000,"position_ms":1000},
		{"t":"не время","kind":"screen_on"},
		{"t":"2026-12-10T06:03:00+05:00","kind":""},
		{"t":"2026-12-10T06:04:00+05:00","kind":"unlocked","extra":{"source":"keyguard"}}
	]}`)
	batch, err := ParseActivityBatch(data, "phone", "subject-id")
	if err != nil {
		t.Fatalf("валидная пачка отвергнута: %v", err)
	}
	if batch.DeviceID != "PKX110" || batch.ChatID != 1986746872 {
		t.Fatalf("device/chat не те: %+v", batch)
	}
	if batch.Received != 5 || batch.Skipped != 2 || len(batch.Events) != 3 {
		t.Fatalf("получено %d, пропущено %d, событий %d", batch.Received, batch.Skipped, len(batch.Events))
	}
	first := batch.Events[0]
	if first.OccurredAt.Location() != time.UTC || first.OccurredAt.Format("15:04:05.000") != "01:01:02.345" {
		t.Errorf("время должно храниться в UTC с миллисекундами, получено %s", first.OccurredAt)
	}
	if first.Source != "phone" || first.Category != "video" || first.Label != "YouTube" {
		t.Errorf("поля события не разобраны: %+v", first)
	}
	media := batch.Events[1]
	if media.State != "playing" || media.Title != "Как работает Kafka" || media.Artist != "Канал" {
		t.Errorf("медиа-событие разобрано неверно: %+v", media)
	}
	var detail map[string]any
	if err := json.Unmarshal(media.Detail, &detail); err != nil {
		t.Fatalf("detail не JSON: %v", err)
	}
	if detail["duration_ms"] != float64(600000) || detail["position_ms"] != float64(1000) || detail["album"] != "" {
		t.Errorf("остальные поля должны уйти в detail: %v", detail)
	}
	if _, ok := detail["title"]; ok {
		t.Errorf("колонки не дублируются в detail: %v", detail)
	}
	if !strings.Contains(string(batch.Events[2].Detail), "keyguard") {
		t.Errorf("неизвестные поля сохраняются в detail: %s", batch.Events[2].Detail)
	}
	if want := time.Date(2026, 12, 10, 5, 0, 0, 0, time.UTC); !batch.CoveredUntil.Equal(want) {
		t.Errorf("покрытие пачки = %s, ожидалось %s (поле to)", batch.CoveredUntil, want)
	}
}

func TestParseActivityBatchErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"не JSON", `[`},
		{"без chat_id", `{"device_id":"d","events":[]}`},
		{"без устройства", `{"chat_id":1,"events":[]}`},
		{"слишком большая пачка", `{"chat_id":1,"device_id":"d","events":[` + strings.TrimSuffix(strings.Repeat(`{"t":"2026-12-10T06:00:00Z","kind":"screen_on"},`, MaxActivityBatchEvents+1), ",") + `]}`},
	}
	for _, tc := range cases {
		if _, err := ParseActivityBatch(json.RawMessage(tc.data), "phone", ""); err == nil {
			t.Errorf("%s: ожидалась ошибка", tc.name)
		}
	}
	batch, err := ParseActivityBatch(json.RawMessage(`{"chat_id":1,"events":[]}`), "phone", "PKX110")
	if err != nil || batch.DeviceID != "PKX110" {
		t.Errorf("device_id берётся из subject, если его нет в данных: %+v, %v", batch, err)
	}
}
