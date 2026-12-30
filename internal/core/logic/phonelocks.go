package logic

import (
	"slices"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type phoneLock struct {
	at     time.Time
	locked bool
}

type PhoneLocks []phoneLock

func PhoneLocksOf(events []models.DeviceEvent) PhoneLocks {
	var out PhoneLocks
	for _, ev := range events {
		if ev.Kind == PhoneLocked || ev.Kind == PhoneUnlocked {
			out = append(out, phoneLock{at: ev.OccurredAt, locked: ev.Kind == PhoneLocked})
		}
	}
	slices.SortStableFunc(out, func(x, y phoneLock) int { return x.at.Compare(y.at) })
	return out
}

func (l PhoneLocks) Locked(at time.Time) bool {
	locked := false
	for _, change := range l {
		if change.at.After(at) {
			break
		}
		locked = change.locked
	}
	return locked
}
