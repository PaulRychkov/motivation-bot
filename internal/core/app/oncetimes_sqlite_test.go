package app

import (
	"context"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestOneDayTimesMoveTheScheduleOnlyForThatDay(t *testing.T) {
	f := newGymFixture(t)
	a, p := f.a, f.p
	ctx := context.Background()
	tomorrow := logic.LocalDate(time.Now().AddDate(0, 0, 1), a.location(p))
	later := logic.LocalDate(time.Now().AddDate(0, 0, 2), a.location(p))
	at := 9 * 60

	if _, err := a.SetOnce(ctx, testChatID, models.OnceRequest{Date: tomorrow, Times: map[string]*int{logic.TopicMorningPlan: &at}}); err != nil {
		t.Fatal(err)
	}
	if got := a.onDay(ctx, p, tomorrow); got.MorningPlanMin != at || got.EveningReviewMin != p.EveningReviewMin {
		t.Fatalf("на этот день план позже, остальное как было: %+v", got)
	}
	if got := a.onDay(ctx, p, later); got.MorningPlanMin != p.MorningPlanMin {
		t.Fatalf("в другие дни время прежнее: %d", got.MorningPlanMin)
	}
	stored, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil || stored.MorningPlanMin != p.MorningPlanMin {
		t.Fatalf("настройка не менялась: %d %v", stored.MorningPlanMin, err)
	}
	sent, err := a.BotMessages(ctx, testChatID)
	if err != nil || len(sent.Once) != 1 || sent.Once[0].Date != tomorrow || sent.Once[0].Times[logic.TopicMorningPlan] != at {
		t.Fatalf("разовое время видно в списке сообщений: %+v %v", sent.Once, err)
	}

	if _, err := a.SetOnce(ctx, testChatID, models.OnceRequest{Date: tomorrow, Times: map[string]*int{logic.TopicMorningPlan: nil}}); err != nil {
		t.Fatal(err)
	}
	if got := a.onDay(ctx, p, tomorrow); got.MorningPlanMin != p.MorningPlanMin {
		t.Fatalf("разовое время снято: %d", got.MorningPlanMin)
	}
}

func TestTheScheduleWaitsForTheOneDayTime(t *testing.T) {
	f := newGymFixture(t)
	atLocalNoon(t, f)
	ctx := context.Background()
	today := logic.LocalDate(time.Now(), f.loc)
	evening := 23 * 60
	planned := func() int64 {
		f.a.schedulerTick(ctx)
		var n int64
		if err := f.a.DB.Model(&models.Intervention{}).Where("chat_profile_id = ? AND kind = ?", f.p.ID, models.KindMorningPlan).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	move := func(at *int) {
		if _, err := f.a.SetOnce(ctx, testChatID, models.OnceRequest{Date: today, Times: map[string]*int{logic.TopicMorningPlan: at}}); err != nil {
			t.Fatal(err)
		}
	}

	move(&evening)
	if n := planned(); n != 0 {
		t.Fatalf("сегодня план ждёт вечера: %d", n)
	}
	move(nil)
	if n := planned(); n != 1 {
		t.Fatalf("без разового времени план уходит по обычному: %d", n)
	}
}
