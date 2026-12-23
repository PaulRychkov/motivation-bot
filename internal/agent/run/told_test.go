package run

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestALateAnswerKeepsTheDayOfTheMessage(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	wrote := time.Date(2026, 12, 22, 22, 58, 0, 0, zone)
	order := models.Order{CreatedAt: wrote, Said: []string{"Сегодня капучино", "и стакан сока"}}
	history := []models.DialogMessage{
		message(models.RoleUser, models.OriginDialog, "Сегодня капучино", wrote),
		message(models.RoleUser, models.OriginDialog, "и стакан сока", wrote.Add(2*time.Minute)),
		message(models.RoleUser, models.OriginDialog, "другое", wrote.Add(time.Hour)),
	}
	told := toldAt(order, history)
	if !told.Equal(wrote.Add(2 * time.Minute)) {
		t.Fatalf("he wrote at %v", told)
	}
	late := toldContext(told, time.Date(2026, 12, 23, 9, 25, 0, 0, zone))
	for _, want := range []string{"вторник, 2026-12-22 в 23:00", "«сегодня» — 2026-12-22", "«вчера» — 2026-12-21", "«завтра» — 2026-12-23"} {
		if !strings.Contains(late, want) {
			t.Errorf("no %q in %q", want, late)
		}
	}
	if soon := toldContext(told, told.Add(time.Minute)); soon != relativeDays {
		t.Errorf("a prompt answer got %q", soon)
	}
}
