package logic

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var timelineDay = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

func at(hh, mm, ss int) time.Time {
	return timelineDay.Add(time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second)
}

func phoneEv(kind string, t time.Time) models.DeviceEvent {
	return models.DeviceEvent{Kind: kind, OccurredAt: t}
}

func appEv(kind string, t time.Time, pkg, label, category string) models.DeviceEvent {
	return models.DeviceEvent{Kind: kind, OccurredAt: t, Package: pkg, Label: label, Category: category}
}

func mediaEv(t time.Time, state, title string, durationMS, positionMS int) models.DeviceEvent {
	detail, _ := json.Marshal(map[string]any{"duration_ms": durationMS, "position_ms": positionMS})
	return models.DeviceEvent{
		Kind: PhoneMedia, OccurredAt: t, Package: "com.google.android.youtube", Label: "YouTube",
		Category: "video", State: state, Title: title, Artist: "Канал", Detail: detail,
	}
}

func buildDay(events []models.DeviceEvent, opts TimelineOptions) PhoneTimeline {
	return BuildPhoneTimeline(events, at(6, 0, 0), at(22, 0, 0), opts)
}

func TestPhoneTimelineBasicIntervals(t *testing.T) {
	events := []models.DeviceEvent{
		appEv(PhoneAppPaused, at(6, 10, 0), "com.google.android.youtube", "YouTube", "video"),
		phoneEv(PhoneScreenOff, at(6, 15, 0)),
		phoneEv(PhoneScreenOn, at(6, 0, 0)),
		phoneEv(PhoneUnlocked, at(6, 0, 10)),
		appEv(PhoneAppResumed, at(6, 0, 20), "com.google.android.youtube", "YouTube", "video"),
		appEv(PhoneAppResumed, at(6, 10, 0), "org.telegram.messenger", "Telegram", "communication"),
	}
	tl := buildDay(events, TimelineOptions{})
	if len(tl.Apps) != 2 {
		t.Fatalf("ожидалось 2 интервала приложений, получено %+v", tl.Apps)
	}
	if tl.Apps[0].Label != "YouTube" || tl.Apps[0].Seconds != 580 || !tl.Apps[0].End.Equal(at(6, 10, 0)) {
		t.Errorf("YouTube: %+v", tl.Apps[0])
	}
	if tl.Apps[1].Label != "Telegram" || tl.Apps[1].Seconds != 300 {
		t.Errorf("Telegram закрывается выключением экрана: %+v", tl.Apps[1])
	}
	if len(tl.Screen) != 1 || tl.Screen[0].Seconds != 900 || tl.ScreenOnSeconds != 900 {
		t.Errorf("экран 06:00–06:15: %+v", tl.Screen)
	}
	if tl.Unlocks != 1 || tl.ScreenOns != 1 || tl.Pickups() != 1 {
		t.Errorf("разблокировки %d, включения %d", tl.Unlocks, tl.ScreenOns)
	}
	if tl.DistractingSeconds != 580 || tl.ForegroundSeconds != 880 || tl.ByCategory["communication"] != 300 {
		t.Errorf("итоги: отвлечения %d, всего %d, по категориям %v", tl.DistractingSeconds, tl.ForegroundSeconds, tl.ByCategory)
	}
	if tl.AppTotals[0].Package != "com.google.android.youtube" || tl.Events != 6 {
		t.Errorf("итоги по приложениям отсортированы по убыванию: %+v, событий %d", tl.AppTotals, tl.Events)
	}
}

func TestThePhoneReadingTheBandIsNotHisScreenTime(t *testing.T) {
	band := func(kind string, moment time.Time) models.DeviceEvent {
		return appEv(kind, moment, bandApp, "Mi Fitness", "health")
	}
	tl := buildDay([]models.DeviceEvent{
		phoneEv(PhoneLocked, at(5, 0, 0)),
		phoneEv(PhoneScreenOn, at(7, 45, 1)), band(PhoneAppResumed, at(7, 45, 2)), band(PhoneAppPaused, at(7, 46, 10)), phoneEv(PhoneScreenOff, at(7, 46, 11)),
		phoneEv(PhoneScreenOn, at(9, 0, 0)), phoneEv(PhoneUnlocked, at(9, 0, 5)), band(PhoneAppResumed, at(9, 0, 10)), phoneEv(PhoneScreenOff, at(9, 2, 0)),
	}, TimelineOptions{})
	if len(tl.Screen) != 1 || tl.ScreenOnSeconds != 120 || len(tl.Apps) != 1 || tl.Apps[0].Seconds != 110 {
		t.Errorf("only what he opened himself counts: screen %+v, apps %+v", tl.Screen, tl.Apps)
	}
}

func TestPhoneTimelineSwitchMergeAndGames(t *testing.T) {
	events := []models.DeviceEvent{
		phoneEv(PhoneScreenOn, at(7, 0, 0)),
		appEv(PhoneAppResumed, at(7, 0, 0), "com.android.chrome", "Chrome", "other"),
		appEv(PhoneAppPaused, at(7, 5, 0), "com.android.chrome", "Chrome", "other"),
		appEv(PhoneAppResumed, at(7, 5, 2), "com.android.chrome", "Chrome", "other"),
		appEv(PhoneAppResumed, at(7, 20, 0), "com.supercell.clashroyale", "Clash Royale", ""),
		phoneEv(PhoneScreenOff, at(7, 50, 0)),
	}
	tl := buildDay(events, TimelineOptions{})
	if len(tl.Apps) != 2 {
		t.Fatalf("соседние интервалы одного приложения склеиваются: %+v", tl.Apps)
	}
	if tl.Apps[0].Seconds != 1200 {
		t.Errorf("Chrome 07:00–07:20 одним интервалом, получено %+v", tl.Apps[0])
	}
	if tl.Apps[1].Category != "games" || tl.Apps[1].Seconds != 1800 {
		t.Errorf("игра по пакету и закрытие следующим событием: %+v", tl.Apps[1])
	}
}

func TestPhoneTimelineOpenIntervalCap(t *testing.T) {
	events := []models.DeviceEvent{
		phoneEv(PhoneScreenOn, at(21, 0, 0)),
		appEv(PhoneAppResumed, at(21, 0, 0), "com.supercell.clashroyale", "Clash Royale", "games"),
	}
	tl := buildDay(events, TimelineOptions{})
	if len(tl.Apps) != 1 || tl.Apps[0].Seconds != 15*60 {
		t.Fatalf("открытый интервал без подтверждения режется на 15 минут: %+v", tl.Apps)
	}
	tl = buildDay(events, TimelineOptions{CoveredUntil: at(21, 40, 0)})
	if tl.Apps[0].Seconds != 40*60 || tl.Screen[0].Seconds != 40*60 {
		t.Errorf("покрытие пачки продлевает открытый интервал до 21:40: %+v", tl.Apps[0])
	}
	tl = buildDay(events, TimelineOptions{CoveredUntil: at(23, 0, 0), OpenCap: 5 * time.Minute})
	if tl.Apps[0].Seconds != 60*60 {
		t.Errorf("интервал обрезается концом окна 22:00: %+v", tl.Apps[0])
	}
}

func TestPhoneTimelineStaleCloseOnMissedScreenOff(t *testing.T) {
	events := []models.DeviceEvent{
		appEv(PhoneAppResumed, at(8, 0, 0), "com.google.android.youtube", "YouTube", "video"),
		phoneEv(PhoneScreenOn, at(11, 0, 0)),
		phoneEv(PhoneScreenOff, at(11, 1, 0)),
		phoneEv(PhoneStartup, at(12, 0, 0)),
	}
	tl := buildDay(events, TimelineOptions{})
	if len(tl.Apps) != 1 || tl.Apps[0].Seconds != 15*60 {
		t.Fatalf("пропущенное выключение экрана не растягивает YouTube на три часа: %+v", tl.Apps)
	}
	if len(tl.Screen) != 2 || tl.Screen[0].Seconds != 15*60 || tl.Screen[1].Seconds != 60 {
		t.Errorf("экран: %+v", tl.Screen)
	}
}

func TestPhoneTimelineMedia(t *testing.T) {
	events := []models.DeviceEvent{
		mediaEv(at(9, 0, 0), MediaPlaying, "Видео A", 600000, 0),
		mediaEv(at(9, 2, 0), MediaBuffering, "Видео A", 600000, 120000),
		mediaEv(at(9, 5, 0), MediaPlaying, "Видео B", 900000, 0),
		mediaEv(at(9, 20, 0), MediaPaused, "Видео B", 900000, 900000),
		mediaEv(at(21, 55, 0), MediaPlaying, "Видео C", 1200000, 0),
		mediaEv(at(15, 0, 0), MediaPlaying, "Видео D", 0, 0),
		phoneEv(PhoneShutdown, at(15, 3, 0)),
	}
	tl := buildDay(events, TimelineOptions{})
	if len(tl.Media) != 4 {
		t.Fatalf("ожидалось 4 интервала медиа, получено %+v", tl.Media)
	}
	byTitle := map[string]int{}
	for _, m := range tl.MediaTotals {
		byTitle[m.Title] = m.Seconds
	}
	if byTitle["Видео A"] != 300 || byTitle["Видео B"] != 900 || byTitle["Видео D"] != 180 {
		t.Errorf("смена ролика и пауза закрывают интервал, выключение телефона — тоже: %v", byTitle)
	}
	if byTitle["Видео C"] != 300 {
		t.Errorf("идущий ролик досчитывается до конца окна: %v", byTitle)
	}
	if tl.MediaTotals[0].Title != "Видео B" || tl.MediaTotals[0].Artist != "Канал" {
		t.Errorf("итоги медиа по убыванию с каналом: %+v", tl.MediaTotals[0])
	}
}

func TestPhoneTimelineClipAndLocation(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Qyzylorda")
	if err != nil {
		t.Skip("нет базы таймзон")
	}
	events := []models.DeviceEvent{
		phoneEv(PhoneUnlocked, at(5, 59, 0)),
		appEv(PhoneAppResumed, at(5, 50, 0), "com.instagram.android", "Instagram", "social"),
		appEv(PhoneAppPaused, at(6, 5, 0), "com.instagram.android", "Instagram", "social"),
	}
	tl := buildDay(events, TimelineOptions{Location: loc})
	if len(tl.Apps) != 1 || tl.Apps[0].Seconds != 300 {
		t.Fatalf("интервал обрезается началом окна: %+v", tl.Apps)
	}
	if tl.Unlocks != 0 || tl.Events != 1 {
		t.Errorf("события до окна не считаются: разблокировок %d, событий %d", tl.Unlocks, tl.Events)
	}
	if tl.Apps[0].Start.Location() != loc || tl.Apps[0].Start.Format("15:04") != "11:00" {
		t.Errorf("время отдаётся в таймзоне профиля: %s", tl.Apps[0].Start)
	}
}
