package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const cutNight = `{"t":"2026-12-08T20:40:00.000Z","kind":"sleep","package":"com.xiaomi.wearable","label":"Mi Fitness","end":"2026-12-09T02:40:00.000Z","record_id":"a","modified_ms":1796784002000}`

func toldNight(t *testing.T, a *App, id, span string) {
	t.Helper()
	signal := fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":"phone.app.heartbeat","subject":"PKX110","time":"2026-12-09T12:00:00Z","datacontenttype":"application/json","data":{
		"device_id":"PKX110","chat_id":%d,"app_version":"1.0.23","trigger":"alarm","enabled":true,"service_running":true,"sent_at":"2026-12-09T12:00:00Z",
		"checks":[{"id":"health_sleep_data","state":"ok","detail":"последний: %s"}],"diagnostics":{"band":{"written_at":"2026-12-09T11:30:00Z"}}}}`, id, testChatID, span)
	if _, err := a.IngestPhoneUsage(context.Background(), []byte(signal)); err != nil {
		t.Fatal(err)
	}
}

func TestTheNightThePhoneToldAboutIsWholeAndTheBandIsKnownFurther(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	healthBatch(t, a, "h1", cutNight)
	if known := a.bandKnownUntil(ctx, testChatID, loc); known == nil || known.Format("15:04") != "02:40" {
		t.Fatalf("known until %v", known)
	}
	toldNight(t, a, "s1", "09.12 01:40–14:26")
	from := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	nights, err := a.healthSessions(ctx, testChatID, from, from.Add(48*time.Hour))
	if err != nil || len(nights) != 1 || nights[0].End.Format("15:04") != "09:26" || nights[0].Cut {
		t.Fatalf("%v %+v", err, nights)
	}
	if known := a.bandKnownUntil(ctx, testChatID, loc); known == nil || known.Format("15:04") != "11:30" {
		t.Errorf("known until %v", known)
	}
	healthBatch(t, a, "h2", `{"t":"2026-12-08T20:40:00.000Z","kind":"sleep","package":"com.xiaomi.wearable","label":"Mi Fitness","end":"2026-12-09T09:26:00.000Z","record_id":"b","modified_ms":1796815000000}`)
	var kept []models.DeviceEvent
	a.DB.Where("kind = ?", logic.PhoneSleep).Find(&kept)
	if len(kept) != 1 || logic.HealthRecordID(kept[0]) != "b" {
		t.Errorf("the full record did not replace the told one: %+v", kept)
	}
}

func TestAQuestionWaitsForTheBandAndIsTakenUpAgain(t *testing.T) {
	a, _ := orderApp(t)
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	answered := openOrder(t, a, testChatID, "а зал где", nil)
	answered.Status, answered.Awaits = models.OrderAnswered, models.AwaitsBand
	if answered, err = a.SaveOrder(ctx, testChatID, answered); err != nil || answered.Awaits != models.AwaitsBand {
		t.Fatalf("%v %+v", err, answered)
	}
	taken := func(at time.Time) bool {
		t.Helper()
		a.resumeAwaited(ctx, p, loc, at)
		o, err := a.GetOrder(ctx, testChatID, answered.ID)
		if err != nil {
			t.Fatal(err)
		}
		return o.Status == models.OrderOpen
	}
	now := time.Now().UTC()
	if taken(now.Add(time.Minute)) {
		t.Fatal("taken up without new data")
	}
	healthBatch(t, a, "h1", cutNight)
	if taken(now.Add(30 * time.Second)) {
		t.Fatal("taken up before the batch has settled")
	}
	if !taken(now.Add(5 * time.Minute)) {
		t.Fatal("new data have come, the question is still waiting")
	}
	again, err := a.GetOrder(ctx, testChatID, answered.ID)
	if err != nil || again.NextAt == nil || again.Awaits != models.AwaitsBand {
		t.Fatalf("%v %+v", err, again)
	}
	end := now.Add(time.Hour)
	healthBatch(t, a, "h3", fmt.Sprintf(`{"t":%q,"kind":"workout","package":"com.xiaomi.wearable","label":"Mi Fitness","end":%q,"record_id":"gym","modified_ms":3,"exercise":"strength_training"}`,
		now.Add(-time.Hour).Format(time.RFC3339), end.Format(time.RFC3339)))
	again.Status = models.OrderAnswered
	if again, err = a.SaveOrder(ctx, testChatID, again); err != nil || again.Awaits != "" {
		t.Errorf("everything is known, the question waits on: %v %+v", err, again)
	}
}
