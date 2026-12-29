package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func chestProgram() *tasksclient.Program {
	return &tasksclient.Program{Title: "Два дня", Days: []tasksclient.ProgramDay{
		{Title: "Грудь и трицепс", Groups: []tasksclient.PlannedGroup{{Name: "Грудь", Sets: 4}, {Name: "Трицепс", Sets: 3}}},
		{Title: "Спина", Groups: []tasksclient.PlannedGroup{{Name: "Спина", Sets: 5}}},
	}}
}

func TestAWalkIsNotTheLastTraining(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	ctx := context.Background()
	now := time.Now().UTC()
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	ago := func(days, h int) time.Time { return w.on(date, h, 0).AddDate(0, 0, -days) }
	w.health(t, logic.PhoneWorkout, ago(3, 19), ago(3, 20), now)
	detail := []byte(`{"record_id":"walk","end":"` + ago(1, 13).UTC().Format(time.RFC3339Nano) + `","exercise":"walking"}`)
	walk := models.DeviceEvent{ChatID: testChatID, DeviceID: "PKX110", Kind: logic.PhoneWorkout, OccurredAt: ago(1, 12).UTC(), Detail: detail, CreatedAt: now}
	if err := w.a.DB.Create(&walk).Error; err != nil {
		t.Fatal(err)
	}
	in, err := w.a.dayReportInput(ctx, w.p, w.loc, date, now)
	if err != nil {
		t.Fatal(err)
	}
	if in.LastWorkout == nil || !in.LastWorkout.Equal(ago(3, 20)) {
		t.Errorf("last training %v, want %v", in.LastWorkout, ago(3, 20))
	}
}

func TestLateDataOfTodayRewritesTheSentReport(t *testing.T) {
	w := newDayWorld(t, gymTasks()...)
	w.atLocalNoon(t)
	ctx := context.Background()
	now := time.Now().UTC()
	unlockedAt(t, w.a, now)
	date := w.a.dayAt(ctx, testChatID, w.loc, now, now).Date
	score := 72.0
	w.program = chestProgram()
	w.food = []tasksclient.DayFood{{
		Date: w.on(date, 0, 0).AddDate(0, 0, -1).Format("2006-01-02"), Meals: 3,
		Rating: tasksclient.Rating{Score: &score, ScoreWord: "хорошо"},
	}}
	if err := w.a.createDayReport(ctx, w.p, w.loc, now, date); err != nil {
		t.Fatal(err)
	}
	var iv models.Intervention
	if err := w.a.DB.Where("kind = ?", models.KindDayReport).First(&iv).Error; err != nil {
		t.Fatal(err)
	}
	if err := w.a.sendIntervention(ctx, iv, nil); err != nil {
		t.Fatal(err)
	}
	shown := func() string {
		sent, ok := w.a.sentDayReport(ctx, w.p, date)
		if !ok {
			t.Fatal("the report was not sent")
		}
		return sent.Text()
	}
	for _, want := range []string{"О тренировке за сегодня", "Рацион: вчера 72 из 100 (хорошо)", "по плану 7"} {
		if !strings.Contains(shown(), want) {
			t.Fatalf("no %q in:\n%s", want, shown())
		}
	}
	first := shown()
	w.a.proactiveTick(ctx)
	if shown() != first {
		t.Fatalf("nothing new, nothing rewritten:\n%s", shown())
	}

	w.health(t, logic.PhoneWorkout, w.on(date, 7, 10), w.on(date, 8, 20), now)
	w.a.proactiveTick(ctx)
	for _, want := range []string{"07:10–08:20", "Состав тренировки не записан"} {
		if !strings.Contains(shown(), want) {
			t.Fatalf("the band data came late, no %q in:\n%s", want, shown())
		}
	}
	if strings.Contains(shown(), "О тренировке за сегодня") {
		t.Fatalf("the training is no longer unknown:\n%s", shown())
	}

	w.told(date, "confirmed", "Грудь")
	w.a.proactiveTick(ctx)
	want := "По программе «Грудь и трицепс»: 3 из 7 подходов; не было: трицепс; меньше плана: грудь на 1"
	if !strings.Contains(shown(), want) {
		t.Fatalf("the sets were told after the report, no %q in:\n%s", want, shown())
	}
}
