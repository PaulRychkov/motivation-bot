package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

func daysAgo(t *testing.T, a *App, days int) string {
	t.Helper()
	return yesterdayNoon(t, a).AddDate(0, 0, 1-days).Format(time.DateOnly)
}

func tellWorkout(t *testing.T, a *App, in models.WorkoutTold) models.WorkoutSaved {
	t.Helper()
	saved, err := a.SaveWorkout(context.Background(), testChatID, in)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func bench() tasksclient.DoneGroup {
	return tasksclient.DoneGroup{Name: "Грудь", Exercises: []tasksclient.DoneExercise{{Name: "Жим лёжа", BySet: []tasksclient.Set{
		{Weight: 60, Reps: 12, Kind: tasksclient.SetWarmup}, {Weight: 90, Reps: 8, Kind: tasksclient.SetWork}, {Weight: 105, Reps: 2, Kind: tasksclient.SetMax}}}}}
}

func TestAToldWorkoutKeepsOnlyWhatWasTold(t *testing.T) {
	a, sender, tasks := formsApp(t)
	saved := tellWorkout(t, a, models.WorkoutTold{Date: daysAgo(t, a, 1), Groups: []tasksclient.DoneGroup{{Name: "бицепс", Partial: true, Exercises: []tasksclient.DoneExercise{{Name: "молотки", Weight: 14}}}}})
	if saved.Before != nil || saved.Program != "Бицепс" || !slices.Equal(saved.Untold, []string{"Квадрицепс", "Задняя дельта"}) {
		t.Errorf("saved %+v", saved)
	}
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if len(w.Groups) != 1 || w.Groups[0].Sets != 0 || !w.Groups[0].Partial || w.Groups[0].PlannedSets != 6 || w.Groups[0].Exercises[0].Sets != 0 || w.Groups[0].Name != "Бицепс" || w.Groups[0].Exercises[0].Name != "Молотки" || w.Status != tasksclient.WorkoutConfirmed {
		t.Errorf("the record %+v", w)
	}
	if got := len(sender.outgoing(t)); got != 0 {
		t.Errorf("%d messages were sent", got)
	}

	again := tellWorkout(t, a, models.WorkoutTold{Date: saved.After.Date, Groups: []tasksclient.DoneGroup{bench()}, Remove: []string{"Бицепс"}})
	if again.Before == nil || again.After.Record != saved.After.Record || len(again.After.Data.Groups) != 1 || again.After.Data.Groups[0].Exercises[0].BySet[2].Kind != tasksclient.SetMax {
		t.Errorf("the correction %+v", again)
	}
	if again.Program != "" || again.After.Data.Title != "Грудь" || again.After.Data.ProgramDay != nil {
		t.Errorf("the chest is not a day of the program: %+v", again)
	}
}

func TestToldGroupsAreAddedAndReplacedByName(t *testing.T) {
	a, _, tasks := formsApp(t)
	date := daysAgo(t, a, 0)
	tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Бицепс", Sets: 6}}})
	tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Квадрицепс", Sets: 4}, {Name: "бицепс", Sets: 5}}})
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if len(w.Groups) != 2 || w.Groups[0].Sets != 5 || w.Groups[1].Order != 2 {
		t.Errorf("groups %+v", w.Groups)
	}
	tellWorkout(t, a, models.WorkoutTold{Date: date, Whole: true, Groups: []tasksclient.DoneGroup{{Name: "Спина", Sets: 7}}})
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if len(w.Groups) != 1 || w.Title != "Спина" {
		t.Errorf("the whole telling left %+v", w)
	}
}

func TestAnAddedActivityKeepsTheTitleAndTheHoursOfTheWorkout(t *testing.T) {
	a, _, tasks := formsApp(t)
	date := daysAgo(t, a, 0)
	first := tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Бицепс", Sets: 6}}})
	started := time.Now().UTC().Truncate(time.Minute).Add(-time.Hour)
	ended := started.Add(20 * time.Minute)
	tellWorkout(t, a, models.WorkoutTold{Date: date, Title: "Растяжка", StartedAt: &started, EndedAt: &ended, Groups: []tasksclient.DoneGroup{{Name: "Растяжка", Note: "20 минут"}}})
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	if len(w.Groups) != 2 || w.Title != first.After.Data.Title || w.StartedAt != nil || !strings.HasPrefix(w.Groups[1].Note, "20 минут, ") || !strings.Contains(w.Groups[1].Note, "–") {
		t.Errorf("the workout became %+v", w)
	}
}

func TestAMeasuredWorkoutKeepsItsFiguresWhenToldAndMoved(t *testing.T) {
	a, _, tasks := formsApp(t)
	start := yesterdayNoon(t, a).UTC()
	end := start.Add(70 * time.Minute)
	from, to := daysAgo(t, a, 1), daysAgo(t, a, 2)
	raw, _ := json.Marshal(map[string]any{"type": "strength", "status": "measured", "source": "health_connect", "started_at": start, "ended_at": end, "calories": 410})
	id := uuid.NewString()
	tasks.records[id] = tasksclient.Record{ID: id, Kind: tasksclient.RecordWorkout, Date: from, Data: raw}

	told := tellWorkout(t, a, models.WorkoutTold{Date: from, Groups: []tasksclient.DoneGroup{bench()}})
	if told.After.Record != id || told.After.Data.StartedAt == nil {
		t.Fatalf("the telling made another record: %+v", told)
	}
	moved, err := a.MoveWorkout(context.Background(), testChatID, models.WorkoutMove{From: from, To: to})
	if err != nil {
		t.Fatal(err)
	}
	if moved.After.Date != to || len(moved.After.Data.Groups) != 1 || moved.Left == nil || moved.Left.Data.Status != tasksclient.WorkoutMeasured || len(moved.Left.Data.Groups) != 0 {
		t.Errorf("moved %+v", moved)
	}
	var left map[string]any
	if err := json.Unmarshal(tasks.records[id].Data, &left); err != nil || left["calories"] != 410.0 || left["started_at"] == nil {
		t.Errorf("the band lost its figures: %v %v", left, err)
	}
	if _, err := a.MoveWorkout(context.Background(), testChatID, models.WorkoutMove{From: from, To: to}); err == nil {
		t.Error("a day without told groups was moved")
	}
}

func TestATellingClosesTheOpenSurvey(t *testing.T) {
	a, _, tasks := formsApp(t)
	ctx, start := context.Background(), yesterdayNoon(t, a).UTC()
	raw, _ := json.Marshal(map[string]any{"type": "strength", "status": "measured", "source": "health_connect", "started_at": start, "ended_at": start.Add(time.Hour)})
	record := tasksclient.Record{ID: uuid.NewString(), Kind: tasksclient.RecordWorkout, Date: daysAgo(t, a, 1), Data: raw}
	tasks.records[record.ID] = record
	card, err := a.OpenForm(ctx, testChatID, contracts.ChannelTelegram, models.FormOpening{Kind: forms.KindWorkout, Workout: &models.WorkoutReport{Record: record.ID, Date: record.Date, Ask: true}})
	if err != nil {
		t.Fatal(err)
	}
	told := tellWorkout(t, a, models.WorkoutTold{Date: record.Date, Groups: []tasksclient.DoneGroup{bench()}})
	if told.After.Record != record.ID {
		t.Fatalf("told to another record: %+v", told)
	}
	closed, err := a.FormByID(ctx, testChatID, card.ID)
	if err != nil || closed.Status != models.FormCancelled {
		t.Errorf("the survey is %q, %v", closed.Status, err)
	}
	var shown int64
	a.DB.Model(&models.DialogMessage{}).Where("form_id IS NOT NULL AND deleted_at IS NULL").Count(&shown)
	if shown != 0 {
		t.Errorf("%d survey messages are left", shown)
	}
}

func recordedWorkout(t *testing.T, tasks *fakeTasks) tasksclient.Workout {
	t.Helper()
	var w tasksclient.Workout
	tasks.only(t, tasksclient.RecordWorkout, &w)
	return w
}

func setsOf(weight float64, reps, times int) []tasksclient.Set {
	return slices.Repeat([]tasksclient.Set{{Weight: weight, Reps: reps}}, times)
}

func TestALaterTellingKeepsWhatItDoesNotMention(t *testing.T) {
	a, _, tasks := formsApp(t)
	date := daysAgo(t, a, 1)
	chest := tasksclient.DoneGroup{Name: "Грудь", Sets: 5, Exercises: []tasksclient.DoneExercise{{Name: "Жим лёжа", Sets: 3, BySet: setsOf(80, 8, 3)}, {Name: "Разводки", Sets: 2, BySet: setsOf(14, 12, 2)}}}
	tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{chest, {Name: "Бицепс", Sets: 6}}})
	tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Грудь", Note: "тяжело", Partial: true}}})
	if w := recordedWorkout(t, tasks); len(w.Groups) != 2 || w.Groups[0].Sets != 5 || len(w.Groups[0].Exercises) != 2 || w.Groups[0].Exercises[0].Count() != 3 {
		t.Fatalf("a remark rewrote the group: %+v", w.Groups)
	}
	part := tasksclient.DoneGroup{Name: "Грудь", Exercises: []tasksclient.DoneExercise{{Name: "жим лёжа", Partial: true, BySet: setsOf(100, 1, 1)}}}
	if _, err := a.SaveWorkout(context.Background(), testChatID, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{part}}); err == nil || !strings.Contains(err.Error(), "подходов: 3") {
		t.Errorf("a part of the sets replaced all of them: %v", err)
	}
	tellWorkout(t, a, models.WorkoutTold{Date: date, Remove: []string{"разводки"}})
	if w := recordedWorkout(t, tasks); w.Groups[0].Sets != 3 || len(w.Groups[0].Exercises) != 1 || w.Groups[1].Sets != 6 {
		t.Errorf("removing one exercise left %+v", w.Groups)
	}
}

func TestANewGroupDoesNotTakeTheSetsOfTheRemovedOne(t *testing.T) {
	a, _, tasks := formsApp(t)
	date, day, id := daysAgo(t, a, 1), 1, uuid.NewString()
	raw, _ := json.Marshal(tasksclient.Workout{Title: "Бицепс", Type: "strength", Status: tasksclient.WorkoutConfirmed, ProgramID: "p1", ProgramDay: &day,
		Groups: []tasksclient.DoneGroup{{Name: "Бицепс", Sets: 6, PlannedSets: 6}, {Name: "Квадрицепс", Skipped: true, PlannedSets: 6}}})
	tasks.records[id] = tasksclient.Record{ID: id, Kind: tasksclient.RecordWorkout, Date: date, Data: raw}
	saved := tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Спина", Sets: 6, Partial: true}}, Remove: []string{"Бицепс"}})
	if w := recordedWorkout(t, tasks); len(w.Groups) != 1 || w.Groups[0].Name != "Спина" || w.Groups[0].Sets != 0 || w.ProgramDay == nil || *w.ProgramDay != 0 || saved.Program != "Спина" {
		t.Fatalf("the replaced day became %+v", w)
	}
	tellWorkout(t, a, models.WorkoutTold{Date: date, Groups: []tasksclient.DoneGroup{{Name: "Спина", Sets: 6}}})
	if w := recordedWorkout(t, tasks); w.Groups[0].Sets != 6 {
		t.Errorf("the number named for the group itself is lost: %+v", w.Groups)
	}
}

func TestByPlanTakesTheSetsFromTheProgram(t *testing.T) {
	a, _, tasks := formsApp(t)
	told := []tasksclient.DoneGroup{{Name: "бицепс", Partial: true}, {Name: "квадрицепс", Partial: true}, {Name: "Грудь", Partial: true}}
	tellWorkout(t, a, models.WorkoutTold{Date: daysAgo(t, a, 1), Groups: told, ByPlan: []string{"бицепс", "грудь"}})
	w := recordedWorkout(t, tasks)
	if w.Groups[0].Sets != 6 || w.Groups[0].Partial || w.Groups[1].Sets != 0 || w.Groups[2].Sets != 0 {
		t.Errorf("by plan %+v", w.Groups)
	}
}

func TestTheJournalDoesNotCountUnnamedSetsAsNone(t *testing.T) {
	got := groupsWords([]tasksclient.DoneGroup{{Name: "Трицепс"}, {Name: "Спина", Sets: 7}})
	if got != "подходы: трицепс (подходы не названы), спина 7" {
		t.Errorf("%q", got)
	}
}
