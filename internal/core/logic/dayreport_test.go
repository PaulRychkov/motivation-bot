package logic

import (
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func focus(title string, h1, m1, h2, m2 int) FocusSession {
	return FocusSession{Title: title, Start: at(h1, m1, 0), End: at(h2, m2, 0)}
}

func phoneApp(label, category string, h1, m1, h2, m2 int) PhoneAppInterval {
	start, end := at(h1, m1, 0), at(h2, m2, 0)
	return PhoneAppInterval{Package: "pkg." + label, Label: label, Category: category, Start: start, End: end, Seconds: int(end.Sub(start) / time.Second)}
}

func phoneOf(unlocks int, apps ...PhoneAppInterval) *PhoneTimeline {
	tl := &PhoneTimeline{Events: 10, Unlocks: unlocks}
	last := at(21, 50, 0)
	tl.LastEventAt = &last
	totals := map[string]*PhoneAppTotal{}
	var order []string
	for _, a := range apps {
		tl.Apps = append(tl.Apps, a)
		tl.ScreenOnSeconds += a.Seconds
		if totals[a.Package] == nil {
			totals[a.Package] = &PhoneAppTotal{Package: a.Package, Label: a.Label, Category: a.Category}
			order = append(order, a.Package)
		}
		totals[a.Package].Seconds += a.Seconds
	}
	for _, p := range order {
		tl.AppTotals = append(tl.AppTotals, *totals[p])
	}
	return tl
}

func event(title, start, end string) models.DayTask {
	return models.DayTask{Title: title, Kind: models.DayTaskEvent, Start: start, End: end, Status: "pending"}
}

func doneEvent(title, start, end string) models.DayTask {
	e := event(title, start, end)
	e.Status = "completed"
	return e
}

func goodDayInput() DayReportInput {
	return DayReportInput{
		Date:          "2026-12-10",
		Location:      time.UTC,
		From:          at(6, 0, 0),
		To:            at(22, 0, 0),
		TargetMinutes: 360,
		TasksOK:       true,
		SessionsOK:    true,
		HealthOK:      true,
		Health: []HealthSession{{
			Kind: PhoneSleep, RecordID: "night", Source: "Mi Fitness",
			Start: time.Date(2026, 12, 9, 22, 30, 0, 0, time.UTC), End: time.Date(2026, 12, 10, 5, 50, 0, 0, time.UTC),
		}},
		Tasks: []models.DayTask{
			event("Сборы в зал", "18:00", "18:30"),
			doneEvent("Зал", "18:30", "19:40"),
			event("Дорога из зала", "19:40", "20:00"),
			{Title: "Работа", Kind: models.DayTaskWindow, Start: "10:00", End: "19:00", Status: "pending"},
			{Title: "Английский", Kind: models.DayTaskEffort, EffortMinutes: 60, ProgressMinutes: 60, Status: "completed"},
			{Title: "Печать", Kind: models.DayTaskEffort, EffortMinutes: 40, ProgressMinutes: 20, Status: "pending"},
		},
		Pomodoro: &models.PomodoroSummary{Total: 12, Credit: 10},
		Sessions: []FocusSession{
			focus("Работа", 7, 0, 8, 30),
			focus("motivation-bot", 10, 0, 12, 0),
			focus("Работа", 14, 0, 15, 30),
			focus("Английский", 16, 0, 17, 0),
		},
		Laptop: &LaptopReport{
			Totals: LaptopTotals{Useful: 24000, Rest: 1200},
			Activities: []LaptopActivity{
				{Activity: "программирование", Kind: "useful", Category: "programming", Seconds: 22800},
				{Activity: "английский", Kind: "useful", Category: "english", Seconds: 1200},
				{Activity: "развлекательное видео", Kind: "rest", Category: "entertainment_video", Seconds: 1200},
			},
			Segments:     40,
			BrowserState: BrowserOK,
			Browser: &BrowserReport{
				Visits:  []BrowserVisit{{URL: "https://youtu.be/x", DurationSeconds: 600}},
				YouTube: []BrowserYouTube{{Title: "Лекция по Go", URL: "https://youtu.be/x", Origin: "local"}},
			},
		},
		Phone: phoneOf(40,
			phoneApp("Telegram", "communication", 12, 10, 12, 20),
			phoneApp("YouTube", "video", 20, 0, 20, 30),
		),
	}
}

func classMinutes(r DayReport) int {
	sum := 0
	for _, c := range r.Classes {
		sum += c.Minutes
	}
	return sum
}

func TestBuildDayReportGoodDay(t *testing.T) {
	r := BuildDayReport(goodDayInput())
	if r.WindowMinutes != 960 || classMinutes(r) != 960 {
		t.Fatalf("каждая минута окна учтена ровно один раз: окно %d, сумма классов %d", r.WindowMinutes, classMinutes(r))
	}
	if r.ProductiveMinutes != 400 || r.UnplacedProductive != 40 || r.FocusMinutes != 360 {
		t.Errorf("продуктивно %d (вне помидоров %d, фокус %d), ожидалось 400/40/360", r.ProductiveMinutes, r.UnplacedProductive, r.FocusMinutes)
	}
	if r.DistractionMinutes != 50 || r.UnplacedDistraction != 20 {
		t.Errorf("отвлечения %d (ноутбук %d), ожидалось 50/20", r.DistractionMinutes, r.UnplacedDistraction)
	}
	if r.SportMinutes != 70 {
		t.Errorf("спорт — только «Зал», без сборов и дороги: %d", r.SportMinutes)
	}
	if r.LongestFocus.Minutes != 120 || r.LongestFocus.From != "10:00" || r.LongestFocus.To != "12:00" {
		t.Errorf("самый длинный фокус: %+v", r.LongestFocus)
	}
	if r.Plan.Percent == nil || *r.Plan.Percent != 79 || r.Plan.EffortDone != 1 || r.Plan.LargestLeftover != "Печать" {
		t.Errorf("план: %+v", r.Plan)
	}
	if r.Score != 8.9 {
		t.Errorf("оценка хорошего дня %.1f, ожидалось 8.9 (%+v)", r.Score, r.ScoreParts)
	}
	if !r.Preliminary || r.CoveragePercent != 60 {
		t.Errorf("40%% окна без данных — оценка предварительная: %v, данных %d%%", r.Preliminary, r.CoveragePercent)
	}
	if r.Pickups == nil || *r.Pickups != 40 {
		t.Errorf("разблокировки: %v", r.Pickups)
	}
	if len(r.YouTube) != 1 || r.YouTube[0].Title != "Лекция по Go" || r.YouTube[0].Minutes != 10 {
		t.Errorf("YouTube с ноутбука берётся из браузера с длительностью визита: %+v", r.YouTube)
	}
	if len(r.Missing()) != 0 {
		t.Errorf("все источники есть, получено %+v", r.Missing())
	}
	if r.Activities[0].Name != "программирование" || r.Activities[0].Minutes != 380 {
		t.Errorf("занятия по убыванию: %+v", r.Activities[0])
	}
}

func TestPlanCompletionAloneDoesNotMakeGoodDay(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0),
		TasksOK: true, SessionsOK: true,
		Tasks:    []models.DayTask{{Title: "Английский", Kind: models.DayTaskEffort, EffortMinutes: 20, ProgressMinutes: 25, Status: "completed"}},
		Pomodoro: &models.PomodoroSummary{Total: 2, Credit: 2},
		Sessions: []FocusSession{focus("Английский", 9, 0, 9, 25), focus("Работа", 11, 0, 11, 25)},
		Phone:    phoneOf(150, phoneApp("YouTube", "video", 13, 0, 16, 0)),
	}
	r := BuildDayReport(in)
	if r.Plan.Percent == nil || *r.Plan.Percent != 100 {
		t.Fatalf("план выполнен полностью: %+v", r.Plan)
	}
	if r.Score >= 3 {
		t.Errorf("день с 50 мин работы и 3 ч YouTube не может быть хорошим при выполненном плане: %.1f %+v", r.Score, r.ScoreParts)
	}
	if r.Score != 1.6 {
		t.Errorf("оценка %.1f, ожидалось 1.6 по формуле", r.Score)
	}
}

func TestEmptyDayScoresZeroAndReportsMissingSources(t *testing.T) {
	r := BuildDayReport(DayReportInput{Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0)})
	if r.Score != 0 || r.UnknownMinutes != 960 {
		t.Errorf("день без данных: оценка %.1f, без данных %d", r.Score, r.UnknownMinutes)
	}
	if len(r.Missing()) != 6 {
		t.Fatalf("все шесть источников отсутствуют: %+v", r.Missing())
	}
	text := RenderDayReport(r)
	if !strings.Contains(text.Facts, "Нет данных: задачи — сервис задач недоступен") ||
		!strings.Contains(text.Facts, "телефон — события телефона за этот день не приходили") {
		t.Errorf("недостающие источники перечисляются одной строкой:\n%s", text.Facts)
	}
	if !strings.Contains(text.Facts, "06:00–22:00 без данных") {
		t.Errorf("пустые часы склеиваются в одну строку:\n%s", text.Facts)
	}
}

func TestDistractionDuringFocusAndSportWins(t *testing.T) {
	in := DayReportInput{
		Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0), SessionsOK: true, TasksOK: true,
		Tasks:    []models.DayTask{doneEvent("Зал", "07:00", "08:00")},
		Sessions: []FocusSession{focus("Работа", 10, 0, 11, 0)},
		Phone: phoneOf(10,
			phoneApp("Instagram", "social", 7, 0, 7, 20),
			phoneApp("Clash Royale", "games", 10, 20, 10, 30),
			phoneApp("Telegram", "communication", 10, 40, 10, 45),
		),
	}
	r := BuildDayReport(in)
	if r.SportMinutes != 40 || r.DistractionMinutes != 30 || r.ProductiveMinutes != 50 {
		t.Errorf("факты телефона перекрывают план: спорт %d, отвлечения %d, продуктивно %d", r.SportMinutes, r.DistractionMinutes, r.ProductiveMinutes)
	}
	if r.LongestFocus.Minutes != 30 || r.LongestFocus.From != "10:30" {
		t.Errorf("отвлечение рвёт фокус, переписка внутри помидора — нет: %+v", r.LongestFocus)
	}
	if len(r.Games) != 1 || r.Games[0].Name != "Clash Royale" || len(r.Social) != 1 {
		t.Errorf("игры и соцсети: %+v %+v", r.Games, r.Social)
	}
}

func TestLongestFocusBridgesShortGaps(t *testing.T) {
	in := DayReportInput{Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0),
		Sessions: []FocusSession{focus("A", 10, 0, 10, 25), focus("A", 10, 27, 10, 52), focus("B", 12, 0, 12, 25), focus("B", 12, 30, 12, 55)}}
	r := BuildDayReport(in)
	if r.LongestFocus.Minutes != 52 || r.LongestFocus.To != "10:52" {
		t.Errorf("пауза в 2 минуты не рвёт фокус, в 5 — рвёт: %+v", r.LongestFocus)
	}
}

func TestIsSportTitle(t *testing.T) {
	cases := map[string]bool{
		"Зал": true, "Тренировка": true, "Утренняя пробежка": true, "Йога": true, "Gym": true,
		"Сборы в зал": false, "Дорога из зала": false, "Обед": false, "Работа": false, "Бегло прочитать": false,
	}
	for title, want := range cases {
		if got := IsSportTitle(title); got != want {
			t.Errorf("IsSportTitle(%q) = %v, ожидалось %v", title, got, want)
		}
	}
}

func TestFocusSessionSpan(t *testing.T) {
	ended := at(10, 25, 0)
	if _, ok := FocusSessionSpan("break", "", at(10, 0, 0), &ended, 0, nil, at(12, 0, 0)); ok {
		t.Error("перерыв не фокус")
	}
	s, ok := FocusSessionSpan("focus", "", at(10, 0, 0), &ended, 300, nil, at(12, 0, 0))
	if !ok || s.End != at(10, 20, 0) || s.Title != "фокус" {
		t.Errorf("пауза вычитается: %+v", s)
	}
	credited := 600
	s, _ = FocusSessionSpan("focus", "Работа", at(10, 0, 0), &ended, 0, &credited, at(12, 0, 0))
	if s.End != at(10, 10, 0) {
		t.Errorf("focus_seconds досрочного завершения главнее длины: %+v", s)
	}
	s, ok = FocusSessionSpan("focus", "Работа", at(11, 50, 0), nil, 0, nil, at(12, 0, 0))
	if !ok || s.End != at(12, 0, 0) {
		t.Errorf("идущий помидор считается до текущего момента: %+v", s)
	}
}

func TestRenderDayReport(t *testing.T) {
	r := BuildDayReport(goodDayInput())
	text := RenderDayReport(r)
	if text.Title != "Итог дня, чт 10.12 (06:00–22:00): 8,9/10 (оценка предварительная: данных 60%)" {
		t.Errorf("заголовок: %q", text.Title)
	}
	for _, want := range []string{
		"Время по видам (16 ч):",
		"• продуктивно — 6 ч 40 мин (42%), из них 40 мин на ноутбуке вне помидоров",
		"• спорт — 1 ч 10 мин (7%)",
		"Самый длинный фокус: 2 ч (10:00–12:00).",
		"Телефон: экран 40 мин, разблокировок 40.",
		"План: 79% — помидоры 10 из 12, задачи на объём 1 из 2.",
		"• программирование — 6 ч 20 мин (ноутбук)",
		"06:00–07:00 без данных",
		"18:00 спорт 30 (Зал), нейтрально 30 (Сборы в зал)",
		"YouTube: «Лекция по Go» — 10 мин, ноутбук",
		"Из чего оценка: объём 4,5 из 4,5 · фокус 1,5 из 1,5 · баланс 1,1 из 2 · спорт 1,0 из 1 · план 0,8 из 1.",
	} {
		if !strings.Contains(text.Facts, want) {
			t.Errorf("в фактах нет %q:\n%s", want, text.Facts)
		}
	}
	if strings.Contains(text.Facts, "Нет данных") {
		t.Errorf("при всех источниках строки «Нет данных» нет")
	}
	if !strings.HasPrefix(text.Insights, "Хорошо: цель по продуктивному времени выполнена") || !strings.Contains(text.Insights, "Завтра: ") {
		t.Errorf("детерминированные выводы:\n%s", text.Insights)
	}
	full := text.Fallback()
	if !strings.HasPrefix(full, text.Title+" — продуктивно 6 ч 40 мин из цели 6 ч") || telegramLength(full) > TelegramTextLimit {
		t.Errorf("фолбэк-текст (%d симв.):\n%s", telegramLength(full), full)
	}
}

func TestComposeDayReportFitsTelegram(t *testing.T) {
	facts := strings.Repeat("строка фактов про день и занятия\n", 400)
	out := ComposeDayReport("Итог дня: 5,0/10", "обоснование", facts, "Хорошо: да\nПлохо: нет\nЗавтра: зал")
	if telegramLength(out) > TelegramTextLimit {
		t.Fatalf("сообщение длиннее лимита Telegram: %d", telegramLength(out))
	}
	if !strings.HasSuffix(out, "Завтра: зал") || !strings.Contains(out, "…") {
		t.Errorf("урезаются факты, а не разбор:\n%s", out[len(out)-200:])
	}
}

func TestParseLaptopReport(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	full := `{"date":"2026-12-10","totals":{"useful_seconds":3600,"remote_seconds":600,"rest_seconds":0,"inactive_screen_seconds":120,"unknown_seconds":0},
		"activities":[{"activity":"программирование","kind":"useful","category":"programming","seconds":3600}],"apps":[],"inactive_screen":[],"segments":12,
		"browser":{"visits":[{"time":"2026-12-10T10:00:00+05:00","url":"https://youtube.com/watch?v=1","title":"t","domain":"youtube.com","origin":"local","origin_device":"","duration_seconds":125.7,"browser":"chrome","device_id":"x"}],
		"youtube":[{"time":"2026-12-10 10:00:00","title":"  Видео  ","url":"https://youtube.com/watch?v=1","origin":"synced","origin_device":"guid"}],
		"by_domain":[{"domain":"youtube.com","visits":3,"seconds":300}]}}`
	r, err := ParseLaptopReport([]byte(full), loc)
	if err != nil || r.BrowserState != BrowserOK || r.UsefulSeconds() != 4200 || !r.Recorded() {
		t.Fatalf("полный отчёт: %+v, %v", r, err)
	}
	if r.Browser.Visits[0].DurationSeconds != 125 || r.Browser.YouTube[0].Title != "Видео" || r.Browser.ByDomain[0].Seconds != 300 {
		t.Errorf("раздел browser: %+v", r.Browser)
	}
	if y := r.Browser.YouTube[0].Time; y == nil || y.Format(time.RFC3339) != "2026-12-10T10:00:00+05:00" {
		t.Errorf("время без зоны читается в таймзоне профиля: %v", y)
	}
	r, err = ParseLaptopReport([]byte(`{"date":"2026-12-10","totals":{},"activities":null,"segments":0}`), loc)
	if err != nil || r.BrowserState != BrowserAbsent || r.Recorded() || r.Activities == nil {
		t.Errorf("отчёт без browser и без данных: %+v, %v", r, err)
	}
	r, err = ParseLaptopReport([]byte(`{"date":"2026-12-10","segments":3,"browser":"сломано"}`), loc)
	if err != nil || r.BrowserState != BrowserUnreadable || !r.Recorded() {
		t.Errorf("испорченный browser не ломает отчёт: %+v, %v", r, err)
	}
	if _, err := ParseLaptopReport([]byte(`<html>`), loc); err == nil {
		t.Error("не-JSON — ошибка")
	}
}

func TestLaptopActivityClass(t *testing.T) {
	cases := []struct {
		kind, category string
		want           DayClass
	}{
		{"useful", "programming", ClassProductive},
		{"remote", "work", ClassProductive},
		{"unplanned", "mail", ClassNeutral},
		{"rest", "entertainment_video", ClassDistraction},
		{"rest", "news", ClassDistraction},
		{"rest", "messaging", ClassNeutral},
		{"unknown", "other", ClassNeutral},
		{"idle", "", ClassUnknown},
	}
	for _, c := range cases {
		if got := LaptopActivityClass(c.kind, c.category); got != c.want {
			t.Errorf("%s/%s = %s, ожидалось %s", c.kind, c.category, got, c.want)
		}
	}
}

func TestLaptopSpanClassAndBusy(t *testing.T) {
	cases := []struct {
		kind, category string
		class          DayClass
		busy           bool
	}{
		{"useful", "programming", ClassProductive, true},
		{"remote", "call", ClassProductive, true},
		{"unplanned", "call", ClassNeutral, true},
		{"unplanned", "popular_science", ClassNeutral, true},
		{"rest", "games", ClassDistraction, false},
		{"inactive_screen", "", ClassNeutral, false},
		{"unknown", "other", ClassUnknown, false},
	}
	for _, c := range cases {
		if got := LaptopSpanClass(c.kind, c.category); got != c.class {
			t.Errorf("%s/%s = %s, ожидалось %s", c.kind, c.category, got, c.class)
		}
		if got := LaptopKindBusy(c.kind); got != c.busy {
			t.Errorf("%s занят = %v, ожидалось %v", c.kind, got, c.busy)
		}
	}
}
