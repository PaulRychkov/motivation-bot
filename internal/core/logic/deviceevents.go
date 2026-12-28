package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const MaxActivityBatchEvents = 1000

const (
	PhoneAppResumed = "app_resumed"
	PhoneAppPaused  = "app_paused"
	PhoneAppStopped = "app_stopped"
	PhoneScreenOn   = "screen_on"
	PhoneScreenOff  = "screen_off"
	PhoneUnlocked   = "unlocked"
	PhoneLocked     = "locked"
	PhoneShutdown   = "shutdown"
	PhoneStartup    = "startup"
	PhoneMedia      = "media"

	MediaPlaying   = "playing"
	MediaPaused    = "paused"
	MediaStopped   = "stopped"
	MediaBuffering = "buffering"
)

var deviceEventColumns = map[string]bool{
	"t": true, "kind": true, "package": true, "label": true, "category": true,
	"state": true, "title": true, "artist": true,
}

type ActivityBatch struct {
	DeviceID     string
	ChatID       int64
	Received     int
	Skipped      int
	CoveredUntil time.Time
	Events       []models.DeviceEvent
}

type activityBatchPayload struct {
	DeviceID string            `json:"device_id"`
	ChatID   int64             `json:"chat_id"`
	Timezone string            `json:"timezone"`
	From     string            `json:"from"`
	To       string            `json:"to"`
	Events   []json.RawMessage `json:"events"`
}

func ParseActivityBatch(data json.RawMessage, source, subject string) (ActivityBatch, error) {
	var payload activityBatchPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ActivityBatch{}, fmt.Errorf("невалидные данные phone.activity.events: %w", err)
	}
	if payload.ChatID == 0 {
		return ActivityBatch{}, fmt.Errorf("phone.activity.events: нужен chat_id")
	}
	deviceID := strings.TrimSpace(payload.DeviceID)
	if deviceID == "" {
		deviceID = strings.TrimSpace(subject)
	}
	if deviceID == "" {
		return ActivityBatch{}, fmt.Errorf("phone.activity.events: нужен device_id или subject")
	}
	if len(payload.Events) > MaxActivityBatchEvents {
		return ActivityBatch{}, fmt.Errorf("phone.activity.events: %d событий в пачке, максимум %d", len(payload.Events), MaxActivityBatchEvents)
	}
	batch := ActivityBatch{DeviceID: deviceID, ChatID: payload.ChatID, Received: len(payload.Events)}
	watched := false
	for _, raw := range payload.Events {
		ev, ok := parseDeviceEvent(raw)
		if !ok {
			batch.Skipped++
			continue
		}
		ev.ChatID = payload.ChatID
		ev.DeviceID = deviceID
		ev.Source = source
		batch.Events = append(batch.Events, ev)
		if IsHealthKind(ev.Kind) {
			continue
		}
		watched = true
		if ev.OccurredAt.After(batch.CoveredUntil) {
			batch.CoveredUntil = ev.OccurredAt
		}
	}
	if to, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(payload.To)); watched && err == nil && to.After(batch.CoveredUntil) {
		batch.CoveredUntil = to.UTC()
	}
	return batch, nil
}

func parseDeviceEvent(raw json.RawMessage) (models.DeviceEvent, bool) {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return models.DeviceEvent{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, stringOf(fields["t"]))
	if err != nil {
		return models.DeviceEvent{}, false
	}
	kind := strings.TrimSpace(stringOf(fields["kind"]))
	if kind == "" {
		return models.DeviceEvent{}, false
	}
	detail := map[string]any{}
	for key, value := range fields {
		if !deviceEventColumns[key] && value != nil {
			detail[key] = value
		}
	}
	detailJSON, err := json.Marshal(detail)
	if err != nil {
		return models.DeviceEvent{}, false
	}
	return models.DeviceEvent{
		Kind:       kind,
		Package:    strings.TrimSpace(stringOf(fields["package"])),
		Label:      strings.TrimSpace(stringOf(fields["label"])),
		Category:   strings.TrimSpace(stringOf(fields["category"])),
		State:      strings.TrimSpace(stringOf(fields["state"])),
		Title:      strings.TrimSpace(stringOf(fields["title"])),
		Artist:     strings.TrimSpace(stringOf(fields["artist"])),
		Detail:     datatypes.JSON(detailJSON),
		OccurredAt: at.UTC().Truncate(time.Microsecond),
	}, true
}
