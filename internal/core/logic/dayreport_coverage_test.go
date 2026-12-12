package logic

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func summaryOf(at time.Time, unlocks int, apps ...PhoneAppTotal) *PhoneDaySummary {
	s := &PhoneDaySummary{At: at, Unlocks: unlocks, Apps: apps}
	for _, a := range apps {
		s.ForegroundSeconds += a.Seconds
	}
	return s
}

func snapshotApps() []PhoneAppTotal {
	return []PhoneAppTotal{
		{Package: "com.google.android.youtube", Label: "YouTube", Category: "video", Seconds: 9517},
		{Package: "com.android.chrome", Label: "Chrome", Category: "other", Seconds: 2869},
		{Package: "com.supercell.brawlstars", Label: "Brawl Stars", Category: "other", Seconds: 1642},
		{Package: "org.telegram.messenger", Label: "Telegram", Category: "communication", Seconds: 670},
		{Package: "com.oneplus.launcher", Label: "Рабочий стол", Category: "other", Seconds: 1250},
	}
}

func TestPhoneSummaryFillsMissingTimeline(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0), TasksOK: true, SessionsOK: true,
		Sessions:     []FocusSession{focus("Работа", 10, 0, 12, 0)},
		PhoneSummary: summaryOf(at(21, 58, 0), 47, snapshotApps()...),
	}
	r := BuildDayReport(in)
	if r.DistractionMinutes != 186 || r.UnplacedPhoneDistr != 186 {
		t.Errorf("YouTube и Brawl Stars из сводки — отвлечения: %d (по сводке %d)", r.DistractionMinutes, r.UnplacedPhoneDistr)
	}
	if r.UnplacedPhone != 266 || classMinutes(r) != 960 {
		t.Errorf("вся сводка разложена в минуты окна без данных: %d, сумма %d", r.UnplacedPhone, classMinutes(r))
	}
	if !r.PhoneMeasured || r.Pickups == nil || *r.Pickups != 47 || *r.PhoneScreenMinutes != 265 || r.PhoneSummaryAt != "21:58" {
		t.Errorf("телефон по сводке: %v %v %v %s", r.PhoneMeasured, r.Pickups, r.PhoneScreenMinutes, r.PhoneSummaryAt)
	}
	for _, m := range r.Missing() {
		if m.Name == "телефон" {
			t.Errorf("сводка — это данные телефона: %+v", m)
		}
	}
	if len(r.Games) != 1 || r.Games[0].Name != "Brawl Stars" || r.TopDistractions[0].Name != "YouTube" {
		t.Errorf("игры и главные отвлечения по сводке: %+v %+v", r.Games, r.TopDistractions)
	}
	text := RenderDayReport(r)
	for _, want := range []string{
		"• отвлечения — 3 ч 06 мин (19%), из них 3 ч 06 мин по сводке телефона",
		"Телефон: в приложениях 4 ч 25 мин, разблокировок 47 — по сводке на 21:58, по часам не разложено.",
		"• YouTube — 2 ч 39 мин (телефон)",
	} {
		if !strings.Contains(text.Facts, want) {
			t.Errorf("в фактах нет %q:\n%s", want, text.Facts)
		}
	}
	if strings.Contains(text.Facts, "20:00 отвлечения") {
		t.Errorf("сводка не раскладывается по часам:\n%s", text.Facts)
	}
}

func TestIncompleteTimelineAddsSummaryRest(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0),
		Phone: phoneOf(5, PhoneAppInterval{Package: "com.google.android.youtube", Label: "YouTube", Category: "video",
			Start: at(20, 0, 0), End: at(20, 30, 0), Seconds: 1800}),
		PhoneSummary: summaryOf(at(21, 58, 0), 47, PhoneAppTotal{Package: "com.google.android.youtube", Label: "YouTube", Category: "video", Seconds: 10800}),
	}
	r := BuildDayReport(in)
	if r.DistractionMinutes != 180 || r.UnplacedPhoneDistr != 150 || *r.Pickups != 47 {
		t.Errorf("неполный таймлайн дополняется остатком сводки: %d (по сводке %d), разблокировок %d", r.DistractionMinutes, r.UnplacedPhoneDistr, *r.Pickups)
	}
	in.PhoneSummary = summaryOf(at(21, 58, 0), 47, PhoneAppTotal{Package: "com.google.android.youtube", Label: "YouTube", Category: "video", Seconds: 2400})
	r = BuildDayReport(in)
	if r.DistractionMinutes != 30 || r.PhoneSummaryAt != "" || *r.Pickups != 5 {
		t.Errorf("полный таймлайн главнее сводки: %d, сводка %q, разблокировок %d", r.DistractionMinutes, r.PhoneSummaryAt, *r.Pickups)
	}
}

func TestMissingPhoneNeverShowsZeroDistraction(t *testing.T) {
	in := goodDayInput()
	in.Phone = nil
	r := BuildDayReport(in)
	if r.PhoneMeasured || !r.Preliminary {
		t.Fatalf("без телефона оценка предварительная: %+v", r)
	}
	for _, p := range r.ScoreParts {
		if p.Key == "balance" && (p.Points != 0 || p.Detail != "отвлечения на телефоне не измерены") {
			t.Errorf("баланс без телефона не начисляется: %+v", p)
		}
	}
	text := RenderDayReport(r)
	if !strings.Contains(text.Justification, "отвлечения на телефоне не измерены") || strings.Contains(text.Justification, "отвлечения 0 мин") {
		t.Errorf("обоснование: %s", text.Justification)
	}
	if !strings.Contains(text.Facts, "телефон не измерен") || !strings.Contains(text.Facts, "Телефон: данных нет, отвлечения на нём не измерены.") {
		t.Errorf("строка отвлечений без телефона:\n%s", text.Facts)
	}
	if strings.Contains(text.Insights, "Завтра: убрать") || strings.Contains(text.Insights, "телефон в другой комнате") {
		t.Errorf("совет про баланс без данных телефона не даётся:\n%s", text.Insights)
	}
}

func laptopTimelineInput() DayReportInput {
	span := func(kind, activity string, h1, m1, h2, m2 int) LaptopSpan {
		return LaptopSpan{Start: at(h1, m1, 0), End: at(h2, m2, 0), Kind: kind, Activity: activity}
	}
	return DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0), TasksOK: true, SessionsOK: true,
		Sessions: []FocusSession{focus("Работа", 9, 0, 10, 0)},
		Laptop: &LaptopReport{
			Totals: LaptopTotals{Useful: 10800, Rest: 1200, Idle: 1800},
			Activities: []LaptopActivity{
				{Activity: "Работа", Kind: "useful", Category: "programming", Seconds: 10800},
				{Activity: "развлекательное видео", Kind: "rest", Category: "entertainment_video", Seconds: 1200},
			},
			Timeline: []LaptopSpan{
				span("useful", "Работа", 9, 0, 12, 0),
				span("inactive_screen", "", 12, 0, 12, 30),
				span("rest", "развлекательное видео", 13, 0, 13, 20),
				span("unknown", "не определено", 14, 0, 15, 0),
			},
			BrowserState: BrowserAbsent,
		},
		Phone: phoneOf(10, phoneApp("Telegram", "communication", 6, 0, 9, 0), phoneApp("Chrome", "other", 13, 20, 22, 0)),
	}
}

func TestLaptopTimelinePlacesMinutesByHour(t *testing.T) {
	r := BuildDayReport(laptopTimelineInput())
	if !r.LaptopByHours || r.UnplacedProductive != 0 || r.ProductiveMinutes != 180 {
		t.Errorf("ноутбук по таймлайну: по часам %v, вне часов %d, продуктивно %d", r.LaptopByHours, r.UnplacedProductive, r.ProductiveMinutes)
	}
	if r.DistractionMinutes != 20 || r.LongestFocus.Minutes != 180 {
		t.Errorf("отдых с развлекательной категорией — отвлечение, работа на ноутбуке — фокус: %d, %+v", r.DistractionMinutes, r.LongestFocus)
	}
	if r.UnknownMinutes != 30 || r.Preliminary || r.CoveragePercent != 97 {
		t.Errorf("день покрыт: без данных %d, предварительная %v, данных %d%%", r.UnknownMinutes, r.Preliminary, r.CoveragePercent)
	}
	text := RenderDayReport(r)
	for _, want := range []string{"09:00 продуктивно 60 (Работа)", "12:00 нейтрально 30 (ноутбук без ввода), без данных 30", "13:00 нейтрально 40 (Chrome), отвлечения 20 (развлекательное видео)"} {
		if !strings.Contains(text.Facts, want) {
			t.Errorf("в часах нет %q:\n%s", want, text.Facts)
		}
	}
	if strings.Contains(text.Title, "предварительная") {
		t.Errorf("при полном покрытии оценка окончательная: %s", text.Title)
	}
}

func TestActivitiesMergedByNameAndClass(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0),
		Laptop: &LaptopReport{Segments: 5, Activities: []LaptopActivity{
			{Activity: "Работа", Kind: "useful", Category: "programming", Seconds: 7980},
			{Activity: "работа ", Kind: "remote", Category: "programming", Seconds: 60},
			{Activity: "не определено", Kind: "unknown", Seconds: 900},
			{Activity: "не определено", Kind: "rest", Category: "other", Seconds: 300},
		}},
	}
	r := BuildDayReport(in)
	if len(r.Activities) != 2 {
		t.Fatalf("дубли склеиваются: %+v", r.Activities)
	}
	if a := r.Activities[0]; a.Name != "Работа" || a.Minutes != 134 || a.Source != "ноутбук" {
		t.Errorf("работа одной строкой: %+v", a)
	}
	if a := r.Activities[1]; a.Name != LaptopUnknownName || a.Minutes != 20 {
		t.Errorf("неопределённое на ноутбуке подписано явно: %+v", a)
	}
}

func TestParseLaptopTimeline(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	raw := `{"date":"2026-12-09","totals":{"useful_seconds":60},"activities":[],"segments":1,"timeline":[
		{"start":"2026-12-09T10:00:00+05:00","end":"2026-12-09T10:30:00+05:00","kind":"useful","activity":"Работа","app":"Code","title":"main.go","session_id":17},
		{"start":"2026-12-09 11:00:00","end":"2026-12-09 11:10:00","kind":"inactive_screen","activity":"","app":"","title":"","session_id":null},
		{"start":"плохо","end":"2026-12-09T12:00:00+05:00","kind":"rest"},
		{"start":"2026-12-09T13:00:00+05:00","end":"2026-12-09T12:00:00+05:00","kind":"rest"}
	]}`
	r, err := ParseLaptopReport([]byte(raw), loc)
	if err != nil || len(r.Timeline) != 2 {
		t.Fatalf("таймлайн ноутбука: %+v, %v", r.Timeline, err)
	}
	if s := r.Timeline[0]; s.SessionID != "17" || s.App != "Code" || s.Start.UTC().Hour() != 5 {
		t.Errorf("первый интервал: %+v", s)
	}
	if s := r.Timeline[1]; s.Start.Format(time.RFC3339) != "2026-12-09T11:00:00+05:00" || s.SessionID != "" {
		t.Errorf("время без зоны — в таймзоне профиля: %+v", s)
	}
	r, err = ParseLaptopReport([]byte(`{"date":"2026-12-09","segments":1,"timeline":"нет"}`), loc)
	if err != nil || len(r.Timeline) != 0 {
		t.Errorf("кривой timeline не ломает отчёт: %+v %v", r.Timeline, err)
	}
}

func TestSampleReport20261209(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	local := func(h, m int) time.Time { return time.Date(2026, 12, 9, h, m, 0, 0, loc) }
	in := DayReportInput{
		Date: "2026-12-09", Location: loc, From: local(6, 0), To: local(22, 0), TargetMinutes: 360,
		TasksOK: true, SessionsOK: true,
		Tasks: []models.DayTask{
			event("Сборы в зал", "06:40", "07:10"),
			event("Зал", "07:10", "08:20"),
			event("Дорога из зала", "08:20", "08:50"),
			{Title: "Работа", Kind: models.DayTaskWindow, Start: "10:00", End: "19:00", Status: "pending"},
			{Title: "Английский", Kind: models.DayTaskEffort, EffortMinutes: 60, ProgressMinutes: 0, Status: "pending"},
		},
		Pomodoro: &models.PomodoroSummary{Total: 23, Credit: 5.5},
		Sessions: []FocusSession{
			{Title: "Работа", Start: local(10, 10), End: local(11, 40)},
			{Title: "Работа", Start: local(14, 0), End: local(14, 43)},
		},
		Laptop: &LaptopReport{
			Date:   "2026-12-09",
			Totals: LaptopTotals{Useful: 13440, Remote: 60, Rest: 1300, Unknown: 1500},
			Activities: []LaptopActivity{
				{Activity: "Работа", Kind: "useful", Category: "programming", Seconds: 7980},
				{Activity: "Работа", Kind: "remote", Category: "programming", Seconds: 60},
				{Activity: "программирование", Kind: "useful", Category: "programming", Seconds: 5460},
				{Activity: "не определено", Kind: "unknown", Seconds: 1500},
				{Activity: "не определено", Kind: "rest", Category: "other", Seconds: 400},
				{Activity: "развлекательное видео", Kind: "rest", Category: "entertainment_video", Seconds: 900},
			},
			Segments:     60,
			BrowserState: BrowserOK,
			Browser: &BrowserReport{
				Visits:  []BrowserVisit{{URL: "https://www.youtube.com/watch?v=a", DurationSeconds: 780}},
				YouTube: []BrowserYouTube{{Title: "Go 1.26: что нового", URL: "https://www.youtube.com/watch?v=a", Origin: "local"}},
			},
		},
		Phone:        &PhoneTimeline{},
		PhoneSummary: summaryOf(local(21, 58), 47, snapshotApps()...),
	}
	r := BuildDayReport(in)
	if classMinutes(r) != 960 {
		t.Fatalf("сумма видов времени %d, окно 960", classMinutes(r))
	}
	if r.DistractionMinutes == 0 || !r.Preliminary {
		t.Errorf("отвлечения %d, предварительная %v", r.DistractionMinutes, r.Preliminary)
	}
	t.Log("\n" + RenderDayReport(r).Fallback())
}

func TestFocusSessionDoesNotOverrideLaptopTimeline(t *testing.T) {
	in := laptopTimelineInput()
	in.Sessions = []FocusSession{focus("Работа", 12, 0, 12, 30), focus("Чтение", 16, 0, 16, 45)}
	r := BuildDayReport(in)
	if r.ProductiveMinutes != 225 {
		t.Errorf("productive %d, want 180 from the laptop timeline plus 45 outside it", r.ProductiveMinutes)
	}
	text := RenderDayReport(r)
	if !strings.Contains(text.Facts, "12:00 нейтрально 30 (ноутбук без ввода)") || !strings.Contains(text.Facts, "16:00 продуктивно 45 (Чтение)") {
		t.Errorf("hours:\n%s", text.Facts)
	}
	if r.FocusMinutes != 75 {
		t.Errorf("focus minutes %d", r.FocusMinutes)
	}
}

func TestDataGapOnlyWhenMostSourcesMissing(t *testing.T) {
	src := func(ok ...bool) DayReport {
		names := []string{"задачи", "помидоры", "ноутбук", "браузер", "телефон", "браслет"}
		var r DayReport
		for i, n := range names {
			r.Sources = append(r.Sources, SourceStatus{Name: n, OK: ok[i]})
		}
		return r
	}
	if g := src(true, true, true, true, true, false).DataGap(); g != "" {
		t.Errorf("одного браслета мало для предупреждения: %q", g)
	}
	if g := src(true, false, false, false, true, true).DataGap(); !strings.Contains(g, "помидоры, ноутбук") {
		t.Errorf("половина источников: %q", g)
	}
	if g := src(true, false, false, false, false, false).DataGap(); !strings.Contains(g, "ни из одного источника") {
		t.Errorf("ничего не пришло: %q", g)
	}
}
