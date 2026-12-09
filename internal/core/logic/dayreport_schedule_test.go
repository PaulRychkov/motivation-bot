package logic

import (
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestDayReportMinute(t *testing.T) {
	own := 1290
	broken := 5000
	if got := DayReportMinute(nil, 1320); got != 1320 {
		t.Errorf("без настройки профиля берётся конфиг: %d", got)
	}
	if got := DayReportMinute(&own, 1320); got != 1290 {
		t.Errorf("настройка профиля главнее конфига: %d", got)
	}
	if got := DayReportMinute(&broken, -1); got != DefaultDayReportMinute {
		t.Errorf("кривые значения дают 22:00: %d", got)
	}
}

func TestDueDayReportAntiDouble(t *testing.T) {
	day := "2026-12-10"
	if due := DueDayReport(1320, 1319, day); len(due) != 0 {
		t.Fatalf("до 22:00 отчёт не положен: %+v", due)
	}
	due := DueDayReport(1320, 1320, day)
	if len(due) != 1 || due[0].Kind != models.KindDayReport || due[0].LocalDate != day {
		t.Fatalf("в 22:00 положен отчёт за этот день: %+v", due)
	}
	sent := map[string]bool{}
	exists := func(kind, localDate string) bool { return sent[kind+"|"+localDate] }
	first := MissingScheduled(due, exists)
	if len(first) != 1 {
		t.Fatalf("первый тик отправляет: %+v", first)
	}
	sent[first[0].Kind+"|"+first[0].LocalDate] = true
	if again := MissingScheduled(DueDayReport(1320, 1390, day), exists); len(again) != 0 {
		t.Errorf("повторный тик того же дня не дублирует: %+v", again)
	}
	evening := DueScheduled(360, 1200, 1320, day)
	if len(evening) != 1 || evening[0].Kind != models.KindEveningReview {
		t.Errorf("вечерний итог в 20:00 живёт отдельно от отчёта: %+v", evening)
	}
}

func TestDayReportStartMinute(t *testing.T) {
	if got := DayReportStartMinute(360, 1320); got != 360 {
		t.Errorf("день начинается с утреннего времени профиля: %d", got)
	}
	if got := DayReportStartMinute(1400, 1320); got != 0 {
		t.Errorf("если утро позже отчёта, окно с полуночи: %d", got)
	}
}

func TestDayReportWindowEnd(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 10, 22, 0, 0, 0, loc)
	end := WindowEnd(models.KindDayReport, now, loc, "2026-12-10", 1200, nil)
	if !end.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, loc)) {
		t.Errorf("окно отчёта — до конца локальных суток: %s", end)
	}
}

func TestProfilePatchDayReportMin(t *testing.T) {
	updates, err := ValidateProfilePatch(map[string]any{"day_report_min": float64(1290)})
	if err != nil || updates["day_report_min"] != 1290 {
		t.Errorf("валидное время отчёта: %v, %v", updates, err)
	}
	updates, err = ValidateProfilePatch(map[string]any{"day_report_min": nil})
	if err != nil || updates["day_report_min"] != nil {
		t.Errorf("null возвращает время по умолчанию: %v, %v", updates, err)
	}
	if _, err := ValidateProfilePatch(map[string]any{"day_report_min": float64(1440)}); err == nil {
		t.Error("1440 вне диапазона минут")
	}
}
