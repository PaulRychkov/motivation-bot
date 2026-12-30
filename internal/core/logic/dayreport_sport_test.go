package logic

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func bandWorkout(id, exercise string, start, end time.Time) HealthSession {
	return HealthSession{Kind: PhoneWorkout, RecordID: id, Exercise: exercise, Source: "Mi Fitness", Start: start, End: end}
}

func gymDayInput() DayReportInput {
	loc, _ := time.LoadLocation("Asia/Qyzylorda")
	local := func(h, m int) time.Time { return time.Date(2026, 12, 11, h, m, 0, 0, loc) }
	return DayReportInput{
		Date: "2026-12-11", Location: loc, From: local(6, 0), To: local(22, 0), TasksOK: true, HealthOK: true,
		Tasks: []models.DayTask{
			event("Сборы в зал", "06:40", "07:10"),
			event("Зал", "07:10", "08:20"),
			event("Дорога из зала", "08:20", "08:50"),
		},
	}
}

func activity(r DayReport, name string) (ActivityLine, bool) {
	for _, a := range r.Activities {
		if a.Name == name {
			return a, true
		}
	}
	return ActivityLine{}, false
}

func TestUnmarkedGymIsNotSport(t *testing.T) {
	r := BuildDayReport(gymDayInput())
	if r.SportMinutes != 0 || r.NeutralMinutes != 0 {
		t.Errorf("зал только в плане, без отметки и браслета — не время дня: спорт %d, прочее %d", r.SportMinutes, r.NeutralMinutes)
	}
	if a, ok := activity(r, "Зал"); ok {
		t.Errorf("план без подтверждения не попадает в занятия: %+v", a)
	}
}

func TestLateGymCountsOnlyTheBandWorkout(t *testing.T) {
	in := gymDayInput()
	loc := in.Location
	in.Health = []HealthSession{bandWorkout("w1", "strength_training", time.Date(2026, 12, 11, 8, 40, 0, 0, loc), time.Date(2026, 12, 11, 9, 20, 0, 0, loc))}
	r := BuildDayReport(in)
	if r.SportMinutes != 40 {
		t.Errorf("план зала и браслет в другое время не складываются (было 70+40=110): %d", r.SportMinutes)
	}
}

func TestMarkedGymCountsOnce(t *testing.T) {
	in := gymDayInput()
	in.Tasks[1] = doneEvent("Зал", "07:10", "08:20")
	loc := in.Location
	in.Health = []HealthSession{bandWorkout("w1", "strength_training", time.Date(2026, 12, 11, 7, 15, 0, 0, loc), time.Date(2026, 12, 11, 8, 15, 0, 0, loc))}
	r := BuildDayReport(in)
	if r.SportMinutes != 70 {
		t.Errorf("отмеченный зал и браслет внутри него — один раз: %d", r.SportMinutes)
	}
	if a, ok := activity(r, "Зал"); !ok || a.Class != ClassSport || a.Source != sourceFact {
		t.Errorf("отмеченный зал — спорт: %+v", a)
	}
}

func TestDuplicateWorkoutBeforeWindowCountsOnce(t *testing.T) {
	in := gymDayInput()
	in.Tasks = nil
	loc := in.Location
	start, end := time.Date(2026, 12, 11, 5, 0, 0, 0, loc), time.Date(2026, 12, 11, 5, 40, 0, 0, loc)
	in.Health = []HealthSession{
		bandWorkout("band", "running", start, end),
		bandWorkout("phone", "running", start.Add(5*time.Minute), end.Add(5*time.Minute)),
		bandWorkout("evening", "yoga", time.Date(2026, 12, 11, 5, 50, 0, 0, loc), time.Date(2026, 12, 11, 6, 20, 0, 0, loc)),
	}
	r := BuildDayReport(in)
	if r.SportMinutes != 75 {
		t.Errorf("пробежка, записанная дважды, считается один раз: 45 до окна + 10 до окна + 20 в окне = 75, получилось %d", r.SportMinutes)
	}
}

func TestWorkoutSecondsBefore(t *testing.T) {
	from := at(6, 0, 0)
	if got := workoutSecondsBefore(nil, from); got != 0 {
		t.Errorf("пусто: %d", got)
	}
	ws := []HealthSession{
		bandWorkout("a", "", at(5, 0, 0), at(5, 30, 0)),
		bandWorkout("b", "", at(5, 10, 0), at(5, 20, 0)),
		bandWorkout("c", "", at(5, 50, 0), at(7, 0, 0)),
		bandWorkout("d", "", at(8, 0, 0), at(9, 0, 0)),
	}
	if got := workoutSecondsBefore(ws, from); got != 40*60 {
		t.Errorf("до окна 30 + 10 минут, вложенная запись не добавляет: %d", got/60)
	}
}

func TestCompletedPlanEventCountsWithEventDay(t *testing.T) {
	day := realizedDay(nil, nil, nil)
	in := eventReportInput(day, nil)
	for _, e := range day.Events {
		if e.Title == "Зал" {
			in.Tasks = append(in.Tasks, doneEvent(e.Title, clock(e.StartMin), clock(e.EndMin())))
		}
	}
	if len(in.Tasks) != 1 {
		t.Fatalf("в плане нет зала: %+v", day.Events)
	}
	r := BuildDayReport(in)
	if r.SportMinutes != 70 {
		t.Errorf("зал по плану, отмеченный выполненным, — спорт: %d", r.SportMinutes)
	}
}

func TestTheJournalTellsWhatKindOfActivityTheBandSaw(t *testing.T) {
	start := time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)
	entries := BuildJournal(JournalInput{From: start.Add(-time.Hour), To: start.Add(2 * time.Hour), Health: []HealthSession{{Kind: PhoneWorkout, Exercise: "walking", Start: start, End: start.Add(time.Hour)}}})
	if len(entries) != 1 || entries[0].Exercise != "walking" {
		t.Errorf("entries %+v", entries)
	}
}

func TestOverlappingSleepRecordsAreOneSleep(t *testing.T) {
	at := func(clock string) time.Time {
		moment, err := time.Parse("2006-01-02 15:04", "2026-12-13 "+clock)
		if err != nil {
			t.Fatal(err)
		}
		return moment
	}
	record := func(id, from, to string, stages ...[3]string) models.DeviceEvent {
		var list []map[string]string
		for _, s := range stages {
			list = append(list, map[string]string{"start": at(s[0]).Format(time.RFC3339), "end": at(s[1]).Format(time.RFC3339), "stage": s[2]})
		}
		detail, _ := json.Marshal(map[string]any{"end": at(to).Format(time.RFC3339), "record_id": id, "stages": list})
		return models.DeviceEvent{Kind: PhoneSleep, OccurredAt: at(from), Detail: detail}
	}
	got := HealthSessions([]models.DeviceEvent{
		record("long", "03:00", "11:00", [3]string{"03:00", "04:00", "deep"}, [3]string{"04:00", "11:00", "light"}),
		record("late", "09:00", "12:00", [3]string{"09:00", "12:00", "rem"}),
		record("nap", "14:00", "15:00"),
	})
	if len(got) != 2 || !got[0].Start.Equal(at("03:00")) || !got[0].End.Equal(at("12:00")) {
		t.Fatalf("sleeps %+v", got)
	}
	if line := sleepLine(got[0], time.UTC); line.Minutes != 540 || line.DeepMinutes != 60 || line.LightMinutes != 420 || line.RemMinutes != 60 {
		t.Errorf("the night counts an hour twice: %+v", line)
	}
}

func TestALateNightIsStillTheNightAndANapIsNot(t *testing.T) {
	sleep := func(from, to string) HealthSession {
		start, _ := time.Parse("2006-01-02 15:04", from)
		end, _ := time.Parse("2006-01-02 15:04", to)
		return HealthSession{Kind: PhoneSleep, RecordID: from, Start: start, End: end}
	}
	late, nap := sleep("2026-12-13 05:30", "2026-12-13 15:40"), sleep("2026-12-13 16:30", "2026-12-13 18:00")
	if got := NightSleep([]HealthSession{late, nap}, "2026-12-13", time.UTC); got == nil || got.RecordID != late.RecordID {
		t.Errorf("a night that ended after three is lost: %+v", got)
	}
	if got := NightSleep([]HealthSession{nap}, "2026-12-13", time.UTC); got != nil {
		t.Errorf("a nap is called a night: %+v", got)
	}
	if got := NightSleep([]HealthSession{sleep("2026-12-13 23:00", "2026-12-14 07:00")}, "2026-12-13", time.UTC); got != nil {
		t.Errorf("the next night is taken for this one: %+v", got)
	}
}
