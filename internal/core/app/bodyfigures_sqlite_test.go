package app

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/cloudevents"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func bodyEvent(at time.Time, id, measure string, value float64, modified int64) string {
	return fmt.Sprintf(`{"t":%q,"kind":"body","package":"com.xiaomi.wearable","label":"Mi Fitness","title":%q,"value":%g,"record_id":%q,"modified_ms":%d}`,
		at.UTC().Format(time.RFC3339Nano), measure, value, id, modified)
}

func sendBody(t *testing.T, a *App, events ...string) {
	t.Helper()
	list := ""
	for i, e := range events {
		if i > 0 {
			list += ","
		}
		list += e
	}
	data := fmt.Sprintf(`{"device_id":"PKX110","chat_id":%d,"events":[%s]}`, testChatID, list)
	res, err := a.storeActivityEvents(context.Background(), cloudevents.Envelope{Source: "phone", Subject: "PKX110", Data: json.RawMessage(data)})
	if err != nil || res.Stored != len(events) {
		t.Fatalf("stored %+v, %v", res, err)
	}
}

func TestBodyFiguresOfThePhoneBecomeRecords(t *testing.T) {
	a, sender, tasks := formsApp(t)
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc := a.location(p)
	morning := time.Date(2026, 12, 14, 8, 1, 10, 0, loc)
	a.syncBody(ctx, p, loc)
	sendBody(t, a, bodyEvent(morning, "w1", "weight", 69.14, 1), bodyEvent(morning.Add(20*time.Second), "f1", "fat", 14.2, 1), bodyEvent(morning, "x1", "mood", 5, 1))
	tasks.broken = true
	a.syncBody(ctx, p, loc)
	tasks.broken = false
	a.syncBody(ctx, p, loc)

	var got map[string]any
	record := tasks.only(t, tasksclient.RecordBody, &got)
	if got["weight"] != 69.1 || got["fat"] != 14.2 || got["source"] != "Mi Fitness" || len(got) != 3 {
		t.Fatalf("figures %v", got)
	}
	if record.Date != "2026-12-14" || record.At == nil || !record.At.Equal(morning) {
		t.Fatalf("date %s, at %v", record.Date, record.At)
	}

	tasks.mu.Lock()
	tasks.records = map[string]tasksclient.Record{}
	tasks.mu.Unlock()
	sendBody(t, a, bodyEvent(morning.Add(24*time.Hour), "h1", "resting_hr", 52.4, 1))
	a.syncBody(ctx, p, loc)
	got = nil
	if next := tasks.only(t, tasksclient.RecordBody, &got); next.Date != "2026-12-15" || got["resting_hr"] != 52.0 {
		t.Fatalf("a removed record came back or the new one is wrong: %+v %v", next, got)
	}

	sendBody(t, a, bodyEvent(morning, "w1", "weight", 69.5, 2))
	a.syncBody(ctx, p, loc)
	tasks.mu.Lock()
	again := tasks.records[record.ID]
	tasks.mu.Unlock()
	got = nil
	if err := json.Unmarshal(again.Data, &got); err != nil || got["weight"] != 69.5 || got["fat"] != 14.2 {
		t.Fatalf("a corrected weighing lost its figures: %v %v", got, err)
	}

	if n := len(sender.outgoing(t)); n != 0 {
		t.Fatalf("%d messages about body figures", n)
	}
	var runs []models.AgentRun
	if err := a.DB.Where("kind = ?", "body").Find(&runs).Error; err != nil || len(runs) != 3 {
		t.Fatalf("%d background runs, %v", len(runs), err)
	}
}
