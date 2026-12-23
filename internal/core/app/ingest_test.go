package app

import (
	"context"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAPhoneThatHangsUpDoesNotLoseItsEvents(t *testing.T) {
	a := sqliteApp(t, "")
	gone, hangUp := context.WithCancel(context.Background())
	hangUp()
	first, err := a.IngestPhoneUsage(gone, activityBatch("b1"))
	if err != nil || first.Stored == 0 {
		t.Fatalf("a received batch is stored whether or not the phone still waits: %+v, %v", first, err)
	}
	again, err := a.IngestPhoneUsage(context.Background(), activityBatch("b1"))
	if err != nil || again.Stored != 0 || again.Duplicates != first.Stored {
		t.Errorf("the repeat of the phone must find everything in place: %+v, %v", again, err)
	}
	var count int64
	if err := a.DB.Model(&models.DeviceEvent{}).Count(&count).Error; err != nil || int(count) != first.Stored {
		t.Errorf("stored %d, in the table %d, %v", first.Stored, count, err)
	}
}
