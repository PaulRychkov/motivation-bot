package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func phoneEvent(id, eventType, data string) []byte {
	return []byte(fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":%q,"subject":"PKX110",
		"time":"2026-12-28T10:00:00Z","datacontenttype":"application/json","data":%s}`, id, eventType, data))
}

func workoutBatch(pulse string) string {
	return fmt.Sprintf(`{"device_id":"PKX110","chat_id":%d,"events":[{"t":"2026-12-28T02:00:00Z","kind":"workout","title":"strength_training",
		"exercise":"strength_training","label":"Mi Fitness","end":"2026-12-28T03:10:00Z","record_id":"w1","modified_ms":5%s}]}`, testChatID, pulse)
}

func TestPhoneChatSyncAndWorkoutFromTwoSendersOnSQLite(t *testing.T) {
	a := sqliteApp(t, "")
	a.Prod = &recordingSender{}
	ctx := context.Background()

	res, err := a.IngestPhoneUsage(ctx, phoneEvent("c1", models.TypePhoneChatSync,
		fmt.Sprintf(`{"device_id":"PKX110","chat_id":%d,"app_version":"1.0.2","health":"ok","usage":"ask"}`, testChatID)))
	if err != nil || res.Status != models.IngestStored {
		t.Fatalf("приём отчёта чата: %+v %v", res, err)
	}
	st := a.PhoneAppStatus(ctx, testChatID)
	if st == nil || st.Chat == nil || st.Chat.Sync.AppVersion != "1.0.2" || !st.Contact().IsZero() {
		t.Fatalf("отчёт чата не сохранён: %+v", st)
	}

	for i, pulse := range []string{`,"hr_avg":121,"kcal":412`, ``} {
		if _, err := a.IngestPhoneUsage(ctx, phoneEvent(fmt.Sprintf("w%d", i), "phone.activity.events", workoutBatch(pulse))); err != nil {
			t.Fatal(err)
		}
	}
	var stored []models.DeviceEvent
	if err := a.DB.Where("chat_id = ? AND kind = ?", testChatID, logic.PhoneWorkout).Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || !strings.Contains(string(stored[0].Detail), `"hr_avg":121`) || !strings.Contains(string(stored[0].Detail), `"kcal":412`) {
		t.Fatalf("тренировка должна остаться одна и с пульсом: %+v", stored)
	}
	if at := a.phoneCoveredUntil(ctx, testChatID); !at.IsZero() {
		t.Errorf("одни тренировки не дают покрытия экрана: %v", at)
	}
}
