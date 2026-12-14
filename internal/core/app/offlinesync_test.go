package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type fakeDay struct {
	mu      sync.Mutex
	occs    map[string][]map[string]any
	batches []pomoclient.OfflineBatch
	refuse  bool
}

func (f *fakeDay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/api/v1/occurrences":
		_ = json.NewEncoder(w).Encode(map[string]any{"occurrences": f.occs[r.URL.Query().Get("from")]})
	case "/api/v1/activity/offline":
		if f.refuse || r.Method != http.MethodPut || r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var b pomoclient.OfflineBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.batches = append(f.batches, b)
		_, _ = w.Write([]byte(`{"saved":1}`))
	case "/api/v1/activity/status":
		_, _ = w.Write([]byte(`{"tracking":false}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeDay) taken() []pomoclient.OfflineBatch {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.batches
	f.batches = nil
	return out
}

func newOfflineFixture(t *testing.T) (*gymFixture, *fakeDay) {
	t.Helper()
	f := newGymFixture(t)
	day := &fakeDay{occs: map[string][]map[string]any{}}
	for id, task := range f.byID {
		day.occs[gymDate] = append(day.occs[gymDate], map[string]any{"task_id": id, "status": "pending", "task": task})
	}
	srv := httptest.NewServer(day)
	t.Cleanup(srv.Close)
	f.a.Tasks = tasksclient.New(srv.URL)
	f.a.PomoReport = pomoclient.NewWithToken(srv.URL, "secret")
	return f, day
}

func (f *gymFixture) sync(minute int) {
	f.a.offlineSyncedAt = map[int64]time.Time{}
	f.a.syncOffline(context.Background(), f.p, f.loc, f.at(minute))
}

func TestOfflineActivityReachesThePomodoro(t *testing.T) {
	f, day := newOfflineFixture(t)
	f.sync(600)
	if got := day.taken(); len(got) != 0 {
		t.Fatalf("nothing is known about the day yet: %+v", got)
	}

	healthBatch(t, f.a, "gym", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"strength_training"}`)
	f.sync(600)
	got := day.taken()
	if len(got) != 1 || got[0].Source != "bot:1986746872" || !got[0].From.Equal(f.at(0)) || !got[0].To.Equal(f.at(1440)) || len(got[0].Segments) != 3 {
		t.Fatalf("one batch for the day with the gym and the road: %+v", got)
	}
	gym := got[0].Segments[1]
	if gym.Activity != "Зал" || gym.Kind != logic.ActivityUseful || gym.Category != logic.OfflineCategorySport || gym.TaskID != "gym" ||
		!gym.StartedAt.Equal(f.at(435)) || !gym.EndedAt.Equal(f.at(505)) {
		t.Fatalf("the gym is useful activity by the band: %+v", gym)
	}

	f.sync(605)
	if got := day.taken(); len(got) != 0 {
		t.Fatalf("an unchanged day is not sent again: %+v", got)
	}

	healthBatch(t, f.a, "gym2", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:35:00.000Z","record_id":"gym","modified_ms":2,"exercise":"strength_training"}`)
	day.refuse = true
	f.sync(610)
	day.refuse = false
	f.sync(615)
	got = day.taken()
	if len(got) != 1 || !got[0].Segments[1].EndedAt.Equal(f.at(515)) {
		t.Fatalf("a correction refused once is sent on the next run: %+v", got)
	}

	for _, occ := range day.occs[gymDate] {
		occ["status"] = "missed"
	}
	f.sync(1440 + 60)
	if got := day.taken(); len(got) != 0 {
		t.Fatalf("the tasks service closing the day does not take the gym back: %+v", got)
	}
	f.a.DB.Where("1 = 1").Delete(&models.DeviceEvent{})
	f.sync(1440 + 70)
	if got := day.taken(); len(got) != 1 || len(got[0].Segments) != 0 {
		t.Fatalf("a workout that went away is taken back: %+v", got)
	}
}

func TestAWorkoutOfASilentPhoneReachesItsDayLater(t *testing.T) {
	f, day := newOfflineFixture(t)
	f.sync(3*1440 + 600)
	if got := day.taken(); len(got) != 0 {
		t.Fatalf("the phone has not answered yet: %+v", got)
	}
	healthBatch(t, f.a, "late", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"strength_training"}`)
	f.sync(3*1440 + 605)
	got := day.taken()
	if len(got) != 1 || !got[0].From.Equal(f.at(0)) || !got[0].To.Equal(f.at(1440)) || len(got[0].Segments) == 0 {
		t.Fatalf("the workout of three days ago belongs to its own day: %+v", got)
	}
	f.sync(3*1440 + 610)
	if got := day.taken(); len(got) != 0 {
		t.Fatalf("an unchanged day is not sent again: %+v", got)
	}
}

func TestOfflineSyncWaitsBetweenRuns(t *testing.T) {
	f, _ := newOfflineFixture(t)
	if !f.a.offlineSyncDue(testChatID, f.at(600)) || f.a.offlineSyncDue(testChatID, f.at(602)) || !f.a.offlineSyncDue(testChatID, f.at(606)) {
		t.Fatal("every five minutes is enough")
	}
}

func todayFixture(t *testing.T) (*App, string, *time.Location) {
	t.Helper()
	f, day := newOfflineFixture(t)
	today := logic.LocalDate(time.Now(), f.loc)
	day.occs[today] = day.occs[gymDate]
	return f.a, today, f.loc
}

func eventRun(t *testing.T, a *App, taskID string) models.EventRun {
	t.Helper()
	var runs []models.EventRun
	if err := a.DB.Where("task_id = ?", taskID).Find(&runs).Error; err != nil || len(runs) != 1 {
		t.Fatalf("one record per event: %+v %v", runs, err)
	}
	return runs[0]
}

func TestUserCorrectsTheTimeOfAnEvent(t *testing.T) {
	a, _, _ := todayFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал"}); err != nil {
		t.Fatal(err)
	}
	first := eventRun(t, a, "gym").StartedAt
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал"}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "gym").StartedAt; !got.Equal(first) {
		t.Fatalf("repeating «started» without a time changes nothing: %s", got)
	}
	start, end := now.Add(-40*time.Second), now.Add(-10*time.Second)
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "зал", StartedAt: &start}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "gym"); !got.StartedAt.Equal(start) {
		t.Fatalf("the time the user named replaces the recorded one: %+v", got)
	}
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал", EndedAt: &end}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "gym"); !got.StartedAt.Equal(start) || got.EndedAt == nil || !got.EndedAt.Equal(end) {
		t.Fatalf("the end is added to the known start: %+v", got)
	}
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал", StartedAt: &end, EndedAt: &start}); !errors.Is(err, models.ErrInvalid) {
		t.Fatalf("an end before the start is refused: %v", err)
	}
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Баня"}); !errors.Is(err, models.ErrInvalid) || !strings.Contains(err.Error(), "«Зал»") {
		t.Fatalf("an unknown event names the ones there are: %v", err)
	}
}

func TestUserSaysTheEventDidNotHappen(t *testing.T) {
	a, today, loc := todayFixture(t)
	ctx := context.Background()
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал", Cancelled: true}); err != nil {
		t.Fatal(err)
	}
	p, _ := a.ProfileByChatID(ctx, testChatID)
	occs, err := a.Tasks.Occurrences(ctx, today, today, "")
	if err != nil {
		t.Fatal(err)
	}
	byID, plan := occurrencePlan(occs)
	from, _, _ := logic.LocalDayBoundsUTC(loc, today)
	at := from.Add(7*time.Hour + 30*time.Minute)
	day := a.eventDay(ctx, p, loc, at, today, byID, plan)
	if title, busy := day.Busy(at); busy {
		t.Fatalf("the gym is cancelled, the user is free: %q", title)
	}
	if _, err := a.MarkEventStarted(ctx, testChatID, models.EventStartRequest{Title: "Зал"}); err != nil {
		t.Fatal(err)
	}
	if got := eventRun(t, a, "gym"); got.Cancelled {
		t.Fatalf("a later start takes the cancellation back: %+v", got)
	}
}

func TestEndAloneTakesThePlannedLength(t *testing.T) {
	a, _, _ := todayFixture(t)
	end := time.Now().UTC().Truncate(time.Second)
	if _, err := a.MarkEventStarted(context.Background(), testChatID, models.EventStartRequest{Title: "Зал", EndedAt: &end}); err != nil {
		t.Fatal(err)
	}
	got := eventRun(t, a, "gym")
	if !got.StartedAt.Equal(end.Add(-70*time.Minute)) || got.EndedAt == nil || !got.EndedAt.Equal(end) {
		t.Fatalf("a finished event without a known start: %+v", got)
	}
}

func TestMuteStopsWorkNudges(t *testing.T) {
	laptop := &fakeLaptop{}
	srv := httptest.NewServer(laptop)
	defer srv.Close()
	a := sqliteApp(t, srv.URL)
	a.Prod = &recordingSender{}
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	now := time.Date(2026, 12, 11, 14, 0, 0, 0, loc).UTC()
	localDate, localMin := logic.LocalDate(now, loc), logic.LocalMinutes(now, loc)
	byID := map[string]map[string]any{"t1": {"id": "t1", "title": "Диплом", "progress": "needs_action"}}
	occs := []map[string]any{{"task_id": "t1"}}
	laptop.set(map[string]any{"tracking": true, "kind": "rest", "rest_since": now.Add(-time.Hour)}, "idle")
	nudge := func() int {
		p, err := a.ProfileByChatID(ctx, testChatID)
		if err != nil {
			t.Fatal(err)
		}
		day := a.eventDay(ctx, p, loc, now, localDate, byID, occs)
		a.maybeStallNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		a.maybeLaptopRestNudge(ctx, p, loc, now, byID, occs, localDate, localMin, day)
		return len(laptopRestNudges(t, a))
	}
	if _, err := a.UpdateProfile(ctx, testChatID, map[string]any{"muted_until": now.Add(time.Hour).Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if n := nudge(); n != 0 {
		t.Fatalf("the user asked not to be reminded, got %d", n)
	}
	if _, err := a.UpdateProfile(ctx, testChatID, map[string]any{"muted_until": nil}); err != nil {
		t.Fatal(err)
	}
	if n := nudge(); n == 0 {
		t.Fatal("reminders are back")
	}
}

func TestPhoneWithoutHeartbeatIsNoticedWhenItGoesSilent(t *testing.T) {
	a := sqliteApp(t, "")
	a.Cfg.PhoneAppSilentMin = 60
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	if a.phoneAppState(ctx, testChatID) != nil {
		t.Fatal("no phone yet")
	}
	healthBatch(t, a, "w", `{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"yoga"}`)
	if a.PhoneAppStatus(ctx, testChatID) != nil {
		t.Fatal("data alone is not a heartbeat")
	}
	a.DB.Model(&models.DeviceEvent{}).Where("1 = 1").Update("created_at", time.Now().UTC().Add(-5*time.Hour))
	p, _ := a.ProfileByChatID(ctx, testChatID)
	p.QuietStartMin, p.QuietEndMin = nil, nil
	a.checkPhoneApps(ctx, []models.ChatProfile{p})
	a.checkPhoneApps(ctx, []models.ChatProfile{p})
	if texts := sentTexts(sender); len(texts) != 1 || !strings.Contains(texts[0], "не выходило на связь") {
		t.Fatalf("an old app that stopped sending data is reported once: %q", texts)
	}
}
