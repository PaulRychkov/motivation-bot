package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestPhoneSilencesAreCountedByCode(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	a.Prod = &recordingSender{}
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Minute)

	old := logic.PhoneAppState{Heartbeat: logic.PhoneAppHeartbeat{ChatID: testChatID, Enabled: true}, ReceivedAt: now.Add(-50 * time.Hour)}
	value, _ := json.Marshal(old)
	if err := a.UpsertNote(ctx, phoneAppKey(testChatID), value, nil); err != nil {
		t.Fatal(err)
	}
	late := models.DeviceEvent{ID: uuid.New(), ChatID: testChatID, DeviceID: "d", Source: models.SourcePhone, Kind: logic.PhoneScreenOn,
		Detail: datatypes.JSON("{}"), OccurredAt: now.Add(-20 * time.Hour), CreatedAt: now.Add(-17 * time.Hour)}
	if err := a.DB.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := a.IngestPhoneUsage(ctx, heartbeatEvent("h1", `{"id":"autostart","title":"Автозапуск","state":"missing","detail":"выключен","required":true}`)); err != nil {
		t.Fatal(err)
	}

	link, err := a.PhoneLink(ctx, testChatID, "")
	if err != nil {
		t.Fatal(err)
	}
	if link.Count != 1 || link.Silences[0].Minutes != 50*60 || link.Open != nil {
		t.Fatalf("пропуск сигналов и опоздавшие данные сливаются в один эпизод: %+v", link)
	}
	if len(link.Checks) != 1 || !strings.Contains(link.Checks[0], "Автозапуск: нет (выключен)") || link.LastContact == "" {
		t.Fatalf("проверки и время последней связи: %+v", link)
	}
}
