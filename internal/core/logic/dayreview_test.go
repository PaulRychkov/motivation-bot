package logic

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

var reviewLoc = time.FixedZone("UTC+5", 5*3600)

func rv(day, h, m int) time.Time {
	return time.Date(2026, 12, day, h, m, 0, 0, reviewLoc)
}

func lateDay() DayReportInput {
	plan := []PlanEvent{
		{TaskID: "prep", Title: "Сборы в зал", StartMin: 400, DurationMin: 30, ActivityKind: ActivityUnplanned},
		{TaskID: "gym", Title: "Зал", StartMin: 430, DurationMin: 70, ActivityKind: ActivityUseful, MeasuredBy: MeasuredByWorkout},
		{TaskID: "road", Title: "Дорога из зала", StartMin: 500, DurationMin: 30, ActivityKind: ActivityUnplanned},
		{TaskID: "lunch", Title: "Обед", StartMin: 840, DurationMin: 60, ActivityKind: ActivityRest},
	}
	lastWorkout := rv(14, 10, 21)
	covered := rv(15, 22, 0)
	span := func(kind, activity string, h1, m1, h2, m2 int) LaptopSpan {
		return LaptopSpan{Start: rv(15, h1, m1), End: rv(15, h2, m2), Kind: kind, Activity: activity}
	}
	return DayReportInput{
		Date: "2026-12-15", Location: reviewLoc, From: rv(15, 10, 13), To: rv(15, 22, 0), TargetMinutes: 360,
		TasksOK: true, SessionsOK: true, HealthOK: true,
		Health:      []HealthSession{{Kind: PhoneSleep, RecordID: "night", Start: rv(15, 0, 12), End: rv(15, 10, 13)}},
		Wake:        DayWake{At: rv(15, 10, 13), Source: WakeBySleep},
		PlannedWake: rv(15, 6, 0), PlannedEnd: rv(15, 20, 0), LastWorkout: &lastWorkout,
		Events: &EventDay{Day: rv(15, 0, 0), Events: plan},
		Tasks: []models.DayTask{
			{Title: "Работа с ИИ", Kind: models.DayTaskEffort, EffortMinutes: 75, Status: "missed"},
			{Title: "Поиск работы", Kind: models.DayTaskEffort, EffortMinutes: 30, Status: "missed"},
		},
		Laptop: &LaptopReport{
			Segments: 4,
			Activities: []LaptopActivity{
				{Activity: "Работа", Kind: "useful", Category: "programming", Seconds: 4 * 3600},
				{Activity: "Работа с ИИ", Kind: "useful", Category: "programming", Seconds: 36 * 60},
			},
			Timeline: []LaptopSpan{
				span("useful", "Работа", 12, 0, 14, 0),
				span("inactive_screen", "", 14, 0, 16, 0),
				span("useful", "Работа", 16, 0, 18, 0),
				span("useful", "Работа с ИИ", 18, 0, 18, 36),
				span("inactive_screen", "", 18, 36, 22, 0),
			},
		},
		Phone: &PhoneTimeline{Events: 5, CoveredUntil: &covered},
	}
}

func TestALateRiseExplainsTheLostWorkout(t *testing.T) {
	r := BuildDayReport(lateDay())
	want := "Подъём в 10:13, на 4 ч 13 мин позже плана"
	if r.Review.Headline != want {
		t.Errorf("headline %q, want %q", r.Review.Headline, want)
	}
	if r.Review.Tomorrow != "лечь до 23:10, на час раньше прошлой ночи; для подъёма в 06:00 отбой нужен в 22:00" {
		t.Errorf("the step follows from the cause: %q", r.Review.Tomorrow)
	}
	if r.SportMinutes != 0 || r.NeutralMinutes != 0 {
		t.Errorf("the plan slept through is not time spent: sport %d, neutral %d", r.SportMinutes, r.NeutralMinutes)
	}
	text := RenderDayReport(r)
	if strings.Contains(text, "пришлась на сон") || strings.Contains(text, "пропущена") {
		t.Errorf("the band stops at 10:13, so nobody knows about the rest of the day:\n%s", text)
	}
	if !strings.Contains(text, "О тренировке за этот день ничего не известно: данные браслета есть только по 15.12 10:13. Открой Mi Fitness, данные подтянутся, или напиши, что делал") {
		t.Errorf("the missing gym is said once and plainly:\n%s", text)
	}
	for _, gone := range []string{"Обед", "Сборы", "Дорога"} {
		if strings.Contains(text, gone) {
			t.Errorf("%q never happened and must not be in the report:\n%s", gone, text)
		}
	}
	t.Log("\n" + text)
}

func TestEffortCountsTheSameActivityOnTheLaptop(t *testing.T) {
	r := BuildDayReport(lateDay())
	if len(r.Efforts) != 2 || r.Efforts[0].Done != 36 || r.Efforts[0].Goal != 75 || r.Efforts[0].Closed {
		t.Fatalf("efforts %+v", r.Efforts)
	}
	if r.Plan.Percent == nil || *r.Plan.Percent != 24 {
		t.Errorf("plan %+v", r.Plan)
	}
}

func TestUntouchedTaskCountsDaysInARow(t *testing.T) {
	in := lateDay()
	for range 3 {
		in.History = append(in.History, BuildDayReport(lateDay()))
	}
	touched := lateDay()
	touched.Tasks[1].ProgressMinutes = 30
	in.History = append(in.History, BuildDayReport(touched), BuildDayReport(lateDay()))
	r := BuildDayReport(in)
	found := strings.Join(r.Review.Bad, "\n")
	if !strings.Contains(found, "«Поиск работы» (4-й день подряд)") {
		t.Errorf("bad:\n%s", found)
	}
	if !strings.HasSuffix(r.Review.Headline, "(6-й день подряд)") {
		t.Errorf("headline %q", r.Review.Headline)
	}
}

func TestABlindPhoneIsLeftOutOfTheScoreAndSaysWhatToDo(t *testing.T) {
	in := lateDay()
	seen := rv(15, 11, 0)
	in.Phone.CoveredUntil = &seen
	in.Health = nil
	in.Wake = DayWake{At: rv(15, 9, 58), Source: WakeByActivity}
	in.From = rv(15, 9, 58)
	in.PhoneApp = &PhoneAppState{ReceivedAt: seen, Heartbeat: PhoneAppHeartbeat{Enabled: false}}
	r := BuildDayReport(in)
	if r.Score == nil || r.PhoneMeasured || r.DistractionMinutes != 0 {
		t.Fatalf("score %v, phone %v", r.Score, r.PhoneMeasured)
	}
	if !slices.Equal(gapKeys(r), []string{"balance_phone", "sport"}) || r.ScoreBasis < 8 || r.ScoreBasis > 8.2 {
		t.Errorf("a phone seen for an hour and a silent band are left out: %v of %v", gapKeys(r), r.ScoreBasis)
	}
	if r.UnknownMinutes < 300 || r.AwayMinutes > 70 {
		t.Errorf("an idle laptop without the phone is unknown time: unknown %d, away %d", r.UnknownMinutes, r.AwayMinutes)
	}
	text := RenderDayReport(r)
	for _, want := range []string{
		"по неполным данным",
		"Не засчитано ни в плюс, ни в минус: отвлечения на телефоне, спорт.",
		"Не видно: телефон с 11:00 и сон за ночь — сбор выключен в Focus; открой приложение, пропущенное догрузится.",
		"О тренировке за этот день ничего не известно: телефон передал данные только по 11:00. Напиши, что делал",
		"Первая активность в 09:58, на 3 ч 58 мин позже планового подъёма",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Отвлечени") {
		t.Errorf("nothing is said about distractions nobody measured:\n%s", text)
	}
}

func TestALostPlanOfPomodorosIsNotAZero(t *testing.T) {
	in := lateDay()
	in.Pomodoro, in.PomodoroErr = &models.PomodoroSummary{Credit: 1.33, PlanLost: true}, "отвечает 502"
	text := RenderDayReport(BuildDayReport(in))
	for _, want := range []string{"Помидоры 1,33\n", "план помидоров — приложение помидора на ноутбуке не ответило (отвечает 502)"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	in.Pomodoro, in.PomodoroErr = nil, "отвечает 502"
	if text = RenderDayReport(BuildDayReport(in)); strings.Contains(text, "Помидоры 0") {
		t.Errorf("an unknown score is not a zero:\n%s", text)
	}
	in.Pomodoro, in.PomodoroErr = &models.PomodoroSummary{Planned: 9, Credit: 11}, ""
	if text = RenderDayReport(BuildDayReport(in)); !strings.Contains(text, "Помидоры 11 из 9") || strings.Contains(text, "план помидоров") {
		t.Errorf("a known plan:\n%s", text)
	}
}

func TestASilentBandDoesNotProveAMissedWorkout(t *testing.T) {
	stale, morning, evening, nextMorning := rv(14, 15, 27), rv(15, 7, 30), rv(15, 21, 0), rv(16, 9, 0)
	silent := rv(15, 18, 6)
	night := []HealthSession{{Kind: PhoneSleep, RecordID: "night", Start: rv(14, 22, 0), End: rv(15, 6, 10)}}
	for name, c := range map[string]struct {
		band   *time.Time
		phone  *time.Time
		known  *time.Time
		health []HealthSession
		missed bool
		blind  []string
	}{
		"nothing since yesterday": {band: &stale, blind: []string{"О тренировке за этот день и сне за ночь ничего не известно: браслет ничего не передавал с 14.12 15:27. Открой Mi Fitness, данные подтянутся, или напиши, что делал"}},
		"nothing since yesterday and the phone went silent": {band: &stale, phone: &silent, blind: []string{
			"Не видно: телефон с 18:06 — Focus не на связи; открой приложение, пропущенное догрузится.",
			"О тренировке за этот день и сне за ночь ничего не известно: браслет ничего не передавал с 14.12 15:27. Открой Mi Fitness"}},
		"only the night came": {band: &morning, health: night, blind: []string{"О тренировке за этот день ничего не известно: данные браслета есть только по 15.12 06:10. Открой Mi Fitness, данные подтянутся, или напиши, что делал"}},
		"never any data":      {blind: []string{"О тренировке за этот день и сне за ночь ничего не известно: браслет ещё ничего не передавал. Открой Mi Fitness"}},
		"an evening batch that stops in the morning": {band: &evening, health: night, blind: []string{
			"О тренировке за этот день ничего не известно: данные браслета есть только по 15.12 06:10. Открой Mi Fitness"}},
		"the whole day has no gym": {band: &evening, known: &nextMorning, health: night, missed: true},
		"the whole day has no night": {band: &evening, known: &nextMorning, missed: true, blind: []string{
			"Не видно: сон за ночь — браслет его не передал; открой Mi Fitness, данные подтянутся."}},
	} {
		t.Run(name, func(t *testing.T) {
			in := lateDay()
			in.Wake, in.From = DayWake{At: rv(15, 6, 10), Source: WakeByActivity}, rv(15, 6, 10)
			in.Health, in.BandLastSeen, in.BandKnownUntil = c.health, c.band, c.known
			in.PhoneApp = &PhoneAppState{ReceivedAt: rv(15, 21, 55), Heartbeat: PhoneAppHeartbeat{Enabled: true}}
			in.PhoneAppSilent = time.Hour
			if c.phone != nil {
				in.Phone.CoveredUntil, in.PhoneApp.ReceivedAt = c.phone, *c.phone
			}
			text := RenderDayReport(BuildDayReport(in))
			if strings.Contains(text, "Тренировка пропущена") != c.missed {
				t.Errorf("called missed: %v, want %v:\n%s", !c.missed, c.missed, text)
			}
			for _, want := range c.blind {
				if !strings.Contains(text, want) {
					t.Errorf("no %q in:\n%s", want, text)
				}
			}
			if len(c.blind) == 0 && (strings.Contains(text, "Не видно") || strings.Contains(text, "ничего не известно")) {
				t.Errorf("everything has arrived:\n%s", text)
			}
		})
	}
}

func TestAPastDayIsNotBlamedOnTodaysPhone(t *testing.T) {
	in := lateDay()
	in.PhoneApp = &PhoneAppState{ReceivedAt: rv(16, 0, 17), Heartbeat: PhoneAppHeartbeat{Enabled: false}}
	known := rv(16, 9, 0)
	in.BandKnownUntil = &known
	if r := BuildDayReport(in); len(r.Blind) != 0 {
		t.Errorf("everything about that day has arrived: %+v", r.Blind)
	}
}

func TestDistractionsLeadWhenTheyTookTheDay(t *testing.T) {
	in := lateDay()
	in.Wake = DayWake{At: rv(15, 6, 10), Source: WakeBySleep}
	in.From = rv(15, 6, 10)
	in.Health = []HealthSession{{Kind: PhoneSleep, RecordID: "night", Start: rv(14, 22, 0), End: rv(15, 6, 10)}}
	in.Laptop.Timeline = []LaptopSpan{{Start: rv(15, 11, 0), End: rv(15, 12, 0), Kind: "useful", Activity: "Работа"}}
	in.Laptop.Activities = []LaptopActivity{{Activity: "Работа", Kind: "useful", Category: "programming", Seconds: 3600}}
	in.Phone.Apps = []PhoneAppInterval{{Package: "yt", Label: "YouTube", Category: "video", Start: rv(15, 13, 0), End: rv(15, 17, 0), Seconds: 4 * 3600}}
	in.Phone.AppTotals = []PhoneAppTotal{{Package: "yt", Label: "YouTube", Category: "video", Seconds: 4 * 3600}}
	synced := rv(15, 21, 0)
	known := rv(16, 9, 0)
	in.BandLastSeen, in.BandKnownUntil = &synced, &known
	r := BuildDayReport(in)
	if r.Review.Headline != "Отвлечения: YouTube 4 ч, в 4,0 раза больше полезного времени. Самый длинный заход 13:00–17:00" {
		t.Errorf("headline %q", r.Review.Headline)
	}
	if r.Review.Tomorrow != "YouTube — только после двух часов полезной работы" {
		t.Errorf("tomorrow %q", r.Review.Tomorrow)
	}
	if !strings.Contains(strings.Join(r.Review.Bad, "\n"), "Тренировка пропущена: браслет ничего не записал, последняя тренировка 14.12") {
		t.Errorf("bad %q", r.Review.Bad)
	}
}

func TestAGoodDayIsCalledGood(t *testing.T) {
	r := BuildDayReport(goodDayInput())
	if !strings.HasPrefix(r.Review.Headline, "Цель по времени взята: 6 ч 40 мин из 6 ч") {
		t.Errorf("headline %q", r.Review.Headline)
	}
	text := RenderDayReport(r)
	if !strings.HasPrefix(text, "Итог дня, чт 10.12, оценка 9,6 из 10\n") || strings.Count(text, "6 ч 40 мин") != 1 || ScoreIn(text) != "9,6 из 10" {
		t.Errorf("title:\n%s", text)
	}
	if strings.Contains(text, "Не видно") || !strings.Contains(text, "Фокус 2 ч без перерыва, 10:00–12:00") {
		t.Errorf("text:\n%s", text)
	}
	t.Log("\n" + text)
}

func TestNothingIsClaimedAboutADayWithoutData(t *testing.T) {
	r := BuildDayReport(DayReportInput{Date: "2026-12-10", Location: time.UTC, From: at(6, 0, 0), To: at(22, 0, 0)})
	if r.Score != nil || r.UnknownMinutes != 960 || r.Review.Headline != "" || len(r.Review.Bad)+len(r.Review.Good) != 0 || r.Review.Tomorrow != "" {
		t.Errorf("an empty day: %+v", r.Review)
	}
	text := RenderDayReport(r)
	if !strings.HasPrefix(text, "Итог дня, чт 10.12: данных почти нет") || !strings.Contains(text, "Не видно\n• задачи — сервис задач не ответил") {
		t.Errorf("text:\n%s", text)
	}
}

func TestWakeTime(t *testing.T) {
	midnight, planned := rv(15, 0, 0), rv(15, 6, 0)
	sign := func(day, h, m int) Awake { return Awake{From: rv(day, h, m), To: rv(day, h, m)} }
	night := &HealthSession{Kind: PhoneSleep, Start: rv(15, 0, 12), End: rv(15, 10, 13)}
	if w := WakeTime(midnight, planned, night, nil); w.Source != WakeBySleep || !w.At.Equal(night.End) {
		t.Errorf("the band knows best: %+v", w)
	}
	signs := []Awake{sign(14, 23, 41), sign(15, 2, 10), sign(15, 9, 58), sign(15, 14, 0)}
	if w := WakeTime(midnight, planned, nil, signs); w.Source != WakeByActivity || !w.At.Equal(rv(15, 9, 58)) {
		t.Errorf("the longest quiet stretch is the night: %+v", w)
	}
	if w := WakeTime(midnight, planned, nil, nil); w.Source != WakeByPlan || !w.At.Equal(planned) {
		t.Errorf("nothing seen: %+v", w)
	}
	cut := &HealthSession{Kind: PhoneSleep, Start: rv(15, 1, 40), End: rv(15, 7, 40), Modified: rv(15, 7, 49).UnixMilli()}
	if w := WakeTime(midnight, planned, cut, []Awake{sign(15, 1, 35)}); w.Source != WakeByPlan {
		t.Errorf("a night copied while he sleeps has no end yet: %+v", w)
	}
	if w := WakeTime(midnight, planned, cut, []Awake{sign(15, 14, 34)}); w.Source != WakeByActivity || !w.At.Equal(rv(15, 14, 34)) {
		t.Errorf("he got up when he first touched something: %+v", w)
	}
	if w := WakeTime(midnight, planned, cut, []Awake{sign(15, 7, 45)}); w.Source != WakeBySleep || !w.At.Equal(cut.End) {
		t.Errorf("he took the phone at once: %+v", w)
	}
}

func TestDayReportRunDataCarriesTheReview(t *testing.T) {
	raw := string(DayReportRunData(BuildDayReport(lateDay())))
	for _, want := range []string{`"day_report":{"date":"2026-12-15"`, `"headline":"Подъём в 10:13`, `"tomorrow":"лечь до 23:10`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}
	if DayReportRunData(nil) != nil {
		t.Error("no report, no data")
	}
}

func TestANightPassedOnHalfwayIsNotCalledShort(t *testing.T) {
	night := HealthSession{Kind: PhoneSleep, Start: rv(15, 1, 40), End: rv(15, 7, 40), Modified: rv(15, 7, 49).UnixMilli()}
	sign := func(h, m int) Awake { return Awake{From: rv(15, h, m), To: rv(15, h, m)} }
	now := rv(15, 22, 0)
	for name, c := range map[string]struct {
		night HealthSession
		signs []Awake
		now   time.Time
		cut   bool
		awake time.Time
	}{
		"he touched the phone hours later": {night, []Awake{sign(16, 0), sign(14, 34), sign(1, 30)}, now, true, rv(15, 14, 34)},
		"he took the phone at once":        {night, []Awake{sign(14, 34), sign(7, 50)}, now, false, time.Time{}},
		"nothing seen yet":                 {night, nil, rv(15, 9, 30), true, time.Time{}},
		"nothing seen all day":             {night, nil, now, false, time.Time{}},
		"the record is fresh":              {night, nil, rv(15, 7, 55), false, time.Time{}},
		"passed on after waking":           {HealthSession{Kind: PhoneSleep, Start: rv(15, 1, 40), End: rv(15, 7, 40), Modified: rv(15, 11, 0).UnixMilli()}, []Awake{sign(14, 34)}, now, false, time.Time{}},
	} {
		if got := c.night.SeenAfter(c.signs, c.now); got.Cut != c.cut || !got.AwakeAt.Equal(c.awake) {
			t.Errorf("%s: cut %v, awake at %v", name, got.Cut, got.AwakeAt)
		}
	}

	in := lateDay()
	seen := night.SeenAfter([]Awake{sign(14, 34)}, now)
	in.Health = []HealthSession{seen}
	in.Wake = DayWake{At: rv(15, 14, 34), Source: WakeByActivity}
	text := RenderDayReport(BuildDayReport(in))
	if !strings.Contains(text, "браслет передал ночь только до 07:40, первая активность в 14:34") || strings.Contains(text, "Сна всего") {
		t.Errorf("a night passed on halfway is called short:\n%s", text)
	}
}
