package logic

import (
	"strings"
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
	if r.SportMinutes != 0 || r.Classes[1].Minutes != 0 {
		t.Errorf("зал только в плане, без отметки и браслета — не спорт: %d", r.SportMinutes)
	}
	if r.NeutralMinutes != 130 {
		t.Errorf("время зала остаётся в плане как нейтральное: %d", r.NeutralMinutes)
	}
	a, ok := activity(r, "Зал")
	if !ok || a.Class != ClassNeutral || a.Source != sourceUnmarked {
		t.Errorf("зал в занятиях помечен как неотмеченный план: %+v", a)
	}
	for _, p := range r.ScoreParts {
		if p.Key == "sport" && p.Points != 0 {
			t.Errorf("за неотмеченный план баллов за спорт нет: %+v", p)
		}
	}
	if text := RenderDayReport(r).Facts; !strings.Contains(text, "• спорт — 0 мин (0%)") || !strings.Contains(text, "• Зал — 1 ч 10 мин (по расписанию без отметки)") {
		t.Errorf("факты:\n%s", text)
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
	if line := RenderDayReport(r).Facts; !strings.Contains(line, "• спорт — 40 мин (4%)") {
		t.Errorf("факты:\n%s", line)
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
	if a, ok := activity(r, "Зал"); !ok || a.Class != ClassSport || a.Source != sourceSchedule {
		t.Errorf("отмеченный зал — спорт по расписанию: %+v", a)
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
