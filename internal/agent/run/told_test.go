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
	late := toldContext(told, time.Date(2026, 12, 23, 9, 25, 0, 0, zone), "2026-12-22")
	for _, want := range []string{"вторник, 2026-12-22 в 23:00", "«сегодня» — вторник, 2026-12-22", "«вчера» — понедельник, 2026-12-21", "«позавчера» — воскресенье, 2026-12-20", "«завтра» — среда, 2026-12-23"} {
		if !strings.Contains(late, want) {
			t.Errorf("no %q in %q", want, late)
		}
	}
	if soon := toldContext(told, told.Add(time.Minute), "2026-12-22"); strings.Contains(soon, "не сейчас") || !strings.Contains(soon, "«сегодня» — вторник, 2026-12-22") {
		t.Errorf("a prompt answer got %q", soon)
	}
}

func TestTheDayLastsUntilHeSleeps(t *testing.T) {
	zone := time.FixedZone("UTC+5", 5*3600)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, zone) }
	awake := models.DaySnapshot{Date: "2026-12-14", StartedAt: at(14, 0, 40).UTC()}
	slept := models.DaySnapshot{Date: "2026-12-15", StartedAt: at(15, 2, 10).UTC()}
	for name, tc := range map[string]struct {
		day  models.DaySnapshot
		at   time.Time
		want string
	}{
		"after midnight, still awake":              {awake, at(15, 1, 30), "2026-12-14"},
		"in the evening":                           {awake, at(14, 22, 0), "2026-12-14"},
		"before he slept, answered in the morning": {slept, at(15, 1, 30), "2026-12-14"},
		"the evening before":                       {slept, at(14, 21, 0), "2026-12-14"},
		"after sleep":                              {slept, at(15, 9, 0), "2026-12-15"},
		"no snapshot":                              {models.DaySnapshot{}, at(15, 1, 30), "2026-12-15"},
	} {
		if got := livedOn(tc.day, tc.at); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
	night := dateContext(at(15, 1, 30), livedOn(awake, at(15, 1, 30))) + toldContext(at(15, 1, 29), at(15, 1, 30), "2026-12-14")
	for _, want := range []string{"01:30, вторник (2026-12-15)", "«сегодня» — понедельник, 2026-12-14", "«вчера» — воскресенье, 2026-12-13", "«завтра» — вторник, 2026-12-15"} {
		if !strings.Contains(night, want) {
			t.Errorf("no %q in %q", want, night)
		}
	}
}
