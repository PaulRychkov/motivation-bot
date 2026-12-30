package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/sqlitemigrate"
	migrationssqlite "github.com/PaulRychkov/motivation-bot/migrations_sqlite"
)

const testChatID = int64(42004200)

type recordingSender struct {
	mu     sync.Mutex
	topics []string
	values [][]byte
}

func (s *recordingSender) Send(topic, _ string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.topics = append(s.topics, topic)
	s.values = append(s.values, value)
	return nil
}

func sqliteApp(t *testing.T, reportURL string) *App {
	t.Helper()
	path := "file:" + strings.ReplaceAll(filepath.Join(t.TempDir(), "bot.db"), "\\", "/") + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := gorm.Open(gormlite.Open(path), &gorm.Config{
		TranslateError: true, Logger: gormlogger.Default.LogMode(gormlogger.Silent), NowFunc: func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		DefaultTimezone:      "Asia/Qyzylorda",
		DayReportEnabled:     true,
		DayReportMin:         1320,
		DayReportTargetMin:   360,
		PhoneOpenIntervalMin: 15,
		PomodoroReportURL:    reportURL,
		PomodoroReportKey:    "secret",
	}
	a := New(db, nil, cfg, zap.NewNop())
	if _, _, err := a.EnsureProfile(context.Background(), testChatID); err != nil {
		t.Fatal(err)
	}
	return a
}

func activityBatch(id string) []byte {
	return []byte(fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":"phone.activity.events","subject":"PKX110",
		"time":"2026-12-08T11:00:00+05:00","datacontenttype":"application/json","data":{
		"device_id":"PKX110","chat_id":%d,"timezone":"Asia/Qyzylorda",
		"from":"2026-12-08T09:55:00+05:00","to":"2026-12-08T11:00:00+05:00","events":[
		{"t":"2026-12-08T10:00:00.000+05:00","kind":"screen_on"},
		{"t":"2026-12-08T10:00:05.000+05:00","kind":"unlocked"},
		{"t":"2026-12-08T10:00:10.000+05:00","kind":"app_resumed","package":"com.google.android.youtube","label":"YouTube","category":"video"},
		{"t":"2026-12-08T10:01:00.500+05:00","kind":"media","package":"com.google.android.youtube","state":"playing","title":"Как работает Kafka","artist":"Канал"},
		{"t":"2026-12-08T10:30:10.000+05:00","kind":"app_paused","package":"com.google.android.youtube","label":"YouTube","category":"video"},
		{"t":"2026-12-08T10:30:12.000+05:00","kind":"media","package":"com.google.android.youtube","state":"paused","title":"Как работает Kafka","artist":"Канал"},
		{"t":"2026-12-08T10:30:15.000+05:00","kind":"screen_off"}
	]}}`, id, testChatID))
}

func TestActivityEventsIngestAndTimelineOnSQLite(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	first, err := a.IngestPhoneUsage(ctx, activityBatch("b1"))
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != models.IngestStored || first.Received != 7 || first.Stored != 7 || first.Duplicates != 0 {
		t.Fatalf("первая пачка: %+v", first)
	}
	again, err := a.IngestPhoneUsage(ctx, activityBatch("b2"))
	if err != nil {
		t.Fatal(err)
	}
	if again.Stored != 0 || again.Duplicates != 7 {
		t.Fatalf("повторная отправка той же пачки должна целиком уйти в дубликаты: %+v", again)
	}
	tl, err := a.PhoneTimeline(ctx, testChatID, "2026-12-08")
	if err != nil {
		t.Fatal(err)
	}
	if tl.Events != 7 || tl.Unlocks != 1 || tl.ForegroundSeconds != 1800 || tl.DistractingSeconds != 1800 || tl.ScreenOnSeconds != 1815 {
		t.Errorf("таймлайн: события %d, разблокировки %d, передний план %d, отвлечения %d, экран %d",
			tl.Events, tl.Unlocks, tl.ForegroundSeconds, tl.DistractingSeconds, tl.ScreenOnSeconds)
	}
	if len(tl.Media) != 1 || tl.Media[0].Title != "Как работает Kafka" || tl.Media[0].Start.Format("15:04:05") != "10:01:00" {
		t.Errorf("медиа: %+v", tl.Media)
	}
	if tl.Timezone != "Asia/Qyzylorda" || tl.Date != "2026-12-08" {
		t.Errorf("дата/зона: %s %s", tl.Date, tl.Timezone)
	}
}

func TestDayReportToleratesMissingSources(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization")+" "+r.URL.RawQuery)
		mu.Unlock()
		http.Error(w, "no such table: browser_visits", http.StatusInternalServerError)
	}))
	defer srv.Close()
	a := sqliteApp(t, srv.URL)
	ctx := context.Background()
	if _, err := a.IngestPhoneUsage(ctx, activityBatch("b1")); err != nil {
		t.Fatal(err)
	}
	view, err := a.DayReport(ctx, testChatID, "2026-12-08")
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if !slices.Contains(seen, "Bearer secret date=2026-12-08&source=laptop&tz=Asia%2FQyzylorda") {
		t.Errorf("запрос отчёта ноутбука: %v", seen)
	}
	mu.Unlock()
	r := view.Report
	if r.From != "10:00" || r.WakeSource != logic.WakeByActivity || r.To != "00:00" || r.DistractionMinutes != 30 || r.Pickups == nil || *r.Pickups != 1 {
		t.Errorf("окно %s–%s, отвлечения %d, поднятия %v", r.From, r.To, r.DistractionMinutes, r.Pickups)
	}
	var missing []string
	for _, s := range r.Missing() {
		missing = append(missing, s.Name)
	}
	if strings.Join(missing, ",") != "задачи,помидоры,ноутбук,браузер,браслет" {
		t.Errorf("недоступные источники: %v", missing)
	}
	if r.Score != nil || !strings.Contains(view.Message, "данных почти нет") || !strings.Contains(view.Message, "• телефон с 11:00 и сон за ночь") {
		t.Errorf("детерминированный текст:\n%s", view.Message)
	}
}

func TestScheduledDayReportCreatedOncePerDay(t *testing.T) {
	a := sqliteApp(t, "")
	sender := &recordingSender{}
	a.Prod = sender
	ctx := context.Background()
	if _, err := a.IngestPhoneUsage(ctx, activityBatch("b1")); err != nil {
		t.Fatal(err)
	}
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(p.Timezone)
	now := time.Date(2026, 12, 8, 22, 0, 30, 0, loc).UTC()
	for i := 0; i < 2; i++ {
		if err := a.createDayReport(ctx, p, loc, now, "2026-12-08"); err != nil {
			t.Fatalf("запуск %d: %v", i+1, err)
		}
	}
	var ivs []models.Intervention
	if err := a.DB.Where("kind = ?", models.KindDayReport).Find(&ivs).Error; err != nil {
		t.Fatal(err)
	}
	if len(ivs) != 1 {
		t.Fatalf("отчёт о дне за день должен быть один, получено %d", len(ivs))
	}
	if !strings.HasPrefix(ivs[0].Body, "Итог дня, вт 08.12:") || !strings.Contains(ivs[0].Body, "Не видно") {
		t.Errorf("тело интервенции — детерминированный отчёт:\n%s", ivs[0].Body)
	}
	if !ivs[0].WindowEndsAt.After(ivs[0].SentAt) {
		t.Errorf("окно ответа должно идти после отправки: %s / %s", ivs[0].SentAt, ivs[0].WindowEndsAt)
	}
	sender.mu.Lock()
	defer sender.mu.Unlock()
	requests := 0
	for _, topic := range sender.topics {
		if topic == kafkax.TopicAgentRequests {
			requests++
		}
	}
	if requests != 1 {
		t.Errorf("запрос агенту уходит один раз: %v", sender.topics)
	}
}

func snapshotEvent(t *testing.T, a *App, id string, chatID int64, at time.Time, youtubeSeconds int) {
	t.Helper()
	payload := fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":"phone.usage.snapshot","time":%q,"data":{
		"device_id":"PKX110","chat_id":%d,"screen_on":true,"today":{"date":"2026-12-08","total_foreground_seconds":%d,"unlocks":47,"apps":[
		{"package":"com.google.android.youtube","label":"YouTube","category":"video","foreground_seconds":%d},
		{"package":"com.supercell.brawlstars","label":"Brawl Stars","category":"other","foreground_seconds":1642},
		{"package":"org.telegram.messenger","label":"Telegram","category":"communication","foreground_seconds":670}]}}}`,
		id, at.Format(time.RFC3339), chatID, youtubeSeconds+2312, youtubeSeconds)
	ev := models.InboxEvent{EventID: id, Source: models.SourcePhone, Type: models.TypePhoneUsageSnapshot, OccurredAt: at.UTC(), Payload: []byte(payload)}
	if err := a.DB.Create(&ev).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDayReportFallsBackToPhoneSnapshot(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	snapshotEvent(t, a, "s1", testChatID, time.Date(2026, 12, 8, 21, 0, 0, 0, loc), 6000)
	snapshotEvent(t, a, "s2", testChatID, time.Date(2026, 12, 8, 21, 58, 0, 0, loc), 9517)
	snapshotEvent(t, a, "s3", testChatID, time.Date(2026, 12, 8, 23, 30, 0, 0, loc), 12000)
	snapshotEvent(t, a, "s4", 777, time.Date(2026, 12, 8, 21, 59, 0, 0, loc), 30000)
	view, err := a.DayReport(ctx, testChatID, "2026-12-08")
	if err != nil {
		t.Fatal(err)
	}
	r := view.Report
	if r.PhoneSummaryAt != "23:30" || r.Pickups == nil || *r.Pickups != 47 || r.DistractionMinutes != 227 {
		t.Errorf("берётся последняя сводка своего чата до конца окна: %s, %v, отвлечения %d", r.PhoneSummaryAt, r.Pickups, r.DistractionMinutes)
	}
	if !strings.Contains(view.Message, "ноутбук не виден, оценки нет") || !strings.Contains(view.Message, "Отвлечения 3 ч 47 мин (YouTube 3 ч 20 мин, Brawl Stars 27 мин)") {
		t.Errorf("текст отчёта:\n%s", view.Message)
	}
}

func TestDayReportCoversTheEveningAfterTheReportHour(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	snapshotEvent(t, a, "late1", testChatID, time.Date(2026, 12, 8, 22, 10, 0, 0, loc), 9517)
	snapshotEvent(t, a, "late2", testChatID, time.Date(2026, 12, 8, 22, 20, 0, 0, loc), 9900)
	snapshotEvent(t, a, "next", testChatID, time.Date(2026, 12, 9, 0, 5, 0, 0, loc), 100)
	view, err := a.DayReport(ctx, testChatID, "2026-12-08")
	if err != nil {
		t.Fatal(err)
	}
	if view.Report.PhoneSummaryAt != "22:20" || view.Report.DistractionMinutes != 192 {
		t.Errorf("summary at %s, distraction %d", view.Report.PhoneSummaryAt, view.Report.DistractionMinutes)
	}
}

func healthBatch(t *testing.T, a *App, id string, events string) models.IngestResult {
	t.Helper()
	payload := fmt.Sprintf(`{"specversion":"1.0","id":%q,"source":"phone","type":"phone.activity.events","subject":"PKX110","time":"2026-12-09T08:00:00Z","datacontenttype":"application/json","data":{"device_id":"PKX110","chat_id":%d,"timezone":"Asia/Qyzylorda","from":"2026-12-08T18:00:00Z","to":"2026-12-09T04:00:00Z","events":[%s]}}`, id, testChatID, events)
	res, err := a.IngestPhoneUsage(context.Background(), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestANightWrittenAnewUnderAnotherIDReplacesTheCutOne(t *testing.T) {
	night := func(id, end string, modified int) string {
		return fmt.Sprintf(`{"t":"2026-12-08T20:40:00.000Z","kind":"sleep","package":"com.xiaomi.wearable","label":"Mi Fitness","end":%q,"record_id":%q,"modified_ms":%d}`, end, id, modified)
	}
	cut, whole := night("a", "2026-12-09T02:40:00.000Z", 1), night("b", "2026-12-09T09:26:00.000Z", 2)
	for name, batches := range map[string][]string{
		"the whole night comes later":            {cut, whole},
		"the cut one is sent again":              {whole, cut},
		"both come at once":                      {cut + "," + whole},
		"both come at once, the cut one last":    {whole + "," + cut},
		"both are sent again after the whole":    {cut, whole, cut + "," + whole},
		"the same whole night is sent once more": {whole, whole},
	} {
		t.Run(name, func(t *testing.T) {
			a := sqliteApp(t, "")
			for i, b := range batches {
				healthBatch(t, a, fmt.Sprintf("h%d", i), b)
			}
			var kept []models.DeviceEvent
			a.DB.Where("kind = ?", "sleep").Find(&kept)
			if len(kept) != 1 || logic.HealthRecordID(kept[0]) != "b" {
				t.Fatalf("one whole night is kept, got %d: %+v", len(kept), kept)
			}
		})
	}
}

func TestDayReportShowsBandSleepAndWorkouts(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	healthBatch(t, a, "h1", `{"t":"2026-12-08T18:40:00.000Z","kind":"sleep","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T01:20:00.000Z","record_id":"night","modified_ms":1,"stages":[{"start":"2026-12-08T18:40:00.000Z","end":"2026-12-08T20:00:00.000Z","stage":"deep"}]},
		{"t":"2026-12-09T02:15:00.000Z","kind":"workout","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T03:25:00.000Z","record_id":"gym","modified_ms":1,"exercise":"strength_training"}`)
	healthBatch(t, a, "h2", `{"t":"2026-12-08T18:40:00.000Z","kind":"sleep","package":"com.mi.health","label":"Mi Fitness","end":"2026-12-09T01:35:00.000Z","record_id":"night","modified_ms":2,"stages":[{"start":"2026-12-08T18:40:00.000Z","end":"2026-12-08T20:00:00.000Z","stage":"deep"}]}`)
	var rows int64
	a.DB.Model(&models.DeviceEvent{}).Where("kind = ?", "sleep").Count(&rows)
	if rows != 1 {
		t.Fatalf("an updated sleep record must replace the old one, rows %d", rows)
	}
	view, err := a.DayReport(ctx, testChatID, "2026-12-09")
	if err != nil {
		t.Fatal(err)
	}
	r := view.Report
	if r.Sleep == nil || r.Sleep.From != "23:40" || r.Sleep.To != "06:35" || r.Sleep.DeepMinutes != 80 {
		t.Fatalf("night sleep %+v", r.Sleep)
	}
	if len(r.Workouts) != 1 || r.Workouts[0].From != "07:15" || r.Workouts[0].Title != "силовая" || r.Workouts[0].Minutes != 70 {
		t.Fatalf("workouts %+v", r.Workouts)
	}
	if r.SportMinutes < 70 {
		t.Fatalf("band workout must count as sport: %d min", r.SportMinutes)
	}
	if r.Pickups != nil && *r.Pickups != 0 {
		t.Fatalf("band records are not phone pickups: %d", *r.Pickups)
	}
	for _, want := range []string{"Сон 23:40–06:35", "Тренировка 07:15–08:25, 1 ч 10 мин"} {
		if !strings.Contains(view.Message, want) {
			t.Fatalf("report misses %q:\n%s", want, view.Message)
		}
	}
}

func TestDayReportSaysWhenNothingArrived(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "<html>502 Bad Gateway nginx</html>", http.StatusBadGateway)
	}))
	defer srv.Close()
	a := sqliteApp(t, srv.URL)
	ctx := context.Background()
	if _, err := a.IngestPhoneUsage(ctx, activityBatch("b1")); err != nil {
		t.Fatal(err)
	}
	view, err := a.DayReport(ctx, testChatID, "2026-12-09")
	if err != nil {
		t.Fatal(err)
	}
	msg := view.Message
	for _, want := range []string{
		"данных почти нет",
		"• ноутбук — сервер помидоров не ответил (отвечает 502)",
		"• телефон весь день и сон за ночь — данные ещё не дошли",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("нет %q в тексте:\n%s", want, msg)
		}
	}
}
