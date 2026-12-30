package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func (w *dayWorld) on(date string, hour, minute int) time.Time {
	day, _ := time.ParseInLocation("2006-01-02", date, w.loc)
	return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func sportPart(r logic.DayReport) *logic.ScorePart {
	for i := range r.ScoreParts {
		if r.ScoreParts[i].Key == "sport" {
			return &r.ScoreParts[i]
		}
	}
	return nil
}

func TestATrainingToldInWordsCountsInTheDayReport(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	const date = "2026-12-09"
	w.told(date, "confirmed", "Спина", "Бицепс")
	w.health(t, logic.PhoneSleep, w.on(date, 2, 0), w.on(date, 9, 0), w.on(date, 9, 5))
	w.health(t, logic.PhoneSleep, w.on("2026-12-10", 2, 0), w.on("2026-12-10", 9, 0), w.on("2026-12-10", 9, 5))

	r, text := w.report(t, date)
	if !strings.Contains(text, "Спина, Бицепс") || strings.Contains(text, "пропущена") || strings.Contains(text, "тренировки не было") {
		t.Errorf("the told training is in the report:\n%s", text)
	}
	if part := sportPart(r); part == nil || part.Points != part.Max {
		t.Errorf("sport is scored as done: %+v", r.ScoreParts)
	}
	for _, e := range r.Events {
		if e.Title == "Зал" && e.Outcome != logic.OutcomeHappened {
			t.Errorf("the gym happened: %+v", e)
		}
	}
}

func TestADayTheBandHasNotFinishedIsNotCalledMissed(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	const date = "2026-12-09"
	w.health(t, logic.PhoneSleep, w.on(date, 2, 0), w.on(date, 6, 0), w.on(date, 21, 0))

	r, text := w.report(t, date)
	if strings.Contains(text, "пропущена") {
		t.Errorf("a batch received in the evening covers only the morning:\n%s", text)
	}
	if part := sportPart(r); part != nil {
		t.Errorf("sport is not scored: %+v", part)
	}
	if !strings.Contains(text, "данные браслета есть только по 09.12 06:00") {
		t.Errorf("the report names how far the band reaches:\n%s", text)
	}

	w.health(t, logic.PhoneSleep, w.on("2026-12-10", 2, 0), w.on("2026-12-10", 9, 0), w.on("2026-12-10", 9, 5))
	r, text = w.report(t, date)
	if part := sportPart(r); part == nil || part.Points != 0 {
		t.Errorf("with the whole day known the missing training counts: %+v\n%s", r.ScoreParts, text)
	}
}

func TestAStreakIsCountedToItsRealLength(t *testing.T) {
	w := newDayWorld(t, map[string]any{"id": "job", "title": "Поиск работы", "effort_minutes": float64(30), "is_active": true})
	w.worked = func(date string) bool { return date >= "2026-11-30" }

	_, text := w.report(t, "2026-12-09")
	if !strings.Contains(text, "«Поиск работы» (10-й день подряд)") {
		t.Errorf("ten days without movement:\n%s", text)
	}
}

func TestLateDataRewritesAPastDayReport(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	w.atLocalNoon(t)
	ctx := context.Background()
	now := time.Now().UTC()
	unlockedAt(t, w.a, now)
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	yesterday := w.on(date, 0, 0).AddDate(0, 0, -1).Format("2006-01-02")
	if err := w.a.createDayReport(ctx, w.p, w.loc, w.on(yesterday, 22, 0).UTC(), yesterday); err != nil {
		t.Fatal(err)
	}
	var iv models.Intervention
	if err := w.a.DB.Where("kind = ?", models.KindDayReport).First(&iv).Error; err != nil {
		t.Fatal(err)
	}
	if err := w.a.sendIntervention(ctx, iv, nil); err != nil {
		t.Fatal(err)
	}
	shown, ok := w.a.sentDayReport(ctx, w.p, yesterday)
	if !ok || strings.Contains(shown.Text(), "07:10–08:20") {
		t.Fatalf("report before the band data: %v %s", ok, shown.Text())
	}

	w.health(t, logic.PhoneWorkout, w.on(yesterday, 7, 10), w.on(yesterday, 8, 20), now)
	w.a.proactiveTick(ctx)

	shown, _ = w.a.sentDayReport(ctx, w.p, yesterday)
	if !strings.Contains(shown.Text(), "07:10–08:20") || !strings.Contains(shown.Text(), "\n\nДополнен ") || shown.EditedAt == nil {
		t.Errorf("the report was not rewritten:\n%s", shown.Text())
	}
	edited := shown.EditedAt
	w.a.proactiveTick(ctx)
	if again, _ := w.a.sentDayReport(ctx, w.p, yesterday); !again.EditedAt.Equal(*edited) {
		t.Errorf("nothing new, nothing rewritten")
	}
}

func TestTheSnapshotSaysHowFarTheDataReach(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	ctx := context.Background()
	now := time.Now().UTC()
	end := now.Add(-26 * time.Hour)
	w.health(t, logic.PhoneWorkout, end.Add(-time.Hour), end, now)
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	w.told(date, "confirmed", "Грудь")

	snap, err := w.a.DaySnapshot(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	status := strings.Join(snap.DataStatus, "\n")
	for _, want := range []string{"тренировки известны по " + end.In(w.loc).Format("02.01 15:04"), "сон: за эту ночь данных с браслета нет"} {
		if !strings.Contains(status, want) {
			t.Errorf("no %q in:\n%s", want, status)
		}
	}
	if !strings.Contains(strings.Join(snap.Facts, "\n"), "Тренировка с твоих слов: Грудь") {
		t.Errorf("facts %v", snap.Facts)
	}
}

func TestADayWithASentReportKeepsItsRating(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	w.atLocalNoon(t)
	ctx := context.Background()
	now := time.Now().UTC()
	unlockedAt(t, w.a, now)
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	yesterday := w.on(date, 0, 0).AddDate(0, 0, -1).Format("2006-01-02")
	if view, err := w.a.DayReport(ctx, testChatID, yesterday); err != nil || view.Sent != nil {
		t.Fatalf("nothing sent yet: %v %+v", err, view.Sent)
	}
	if err := w.a.createDayReport(ctx, w.p, w.loc, w.on(yesterday, 22, 0).UTC(), yesterday); err != nil {
		t.Fatal(err)
	}
	var iv models.Intervention
	if err := w.a.DB.Where("kind = ?", models.KindDayReport).First(&iv).Error; err != nil {
		t.Fatal(err)
	}
	if err := w.a.sendIntervention(ctx, iv, nil); err != nil {
		t.Fatal(err)
	}
	w.health(t, logic.PhoneWorkout, w.on(yesterday, 7, 10), w.on(yesterday, 8, 20), now)

	view, err := w.a.DayReport(ctx, testChatID, yesterday)
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := w.a.sentDayReport(ctx, w.p, yesterday)
	if view.Sent == nil || view.Sent.Text != shown.Text() || strings.Contains(view.Sent.Text, "07:10–08:20") {
		t.Fatalf("the sent text is returned beside the fresh one: %+v", view.Sent)
	}
}
