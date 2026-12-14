package scenario

import (
	"context"
	"fmt"
	"net/http"
)

// seedTask is one task of the standard day, the shape of Pavel's real day.
type seedTask struct {
	Title    string
	Start    int // minutes from midnight, 0 = no fixed time
	Dur      int
	Effort   int
	Pomodoro bool
	Repeat   string
	Resched  bool
	Priority int
	Kind     string
}

var standardDay = []seedTask{
	{Title: "Сборы в зал", Start: 400, Dur: 20, Repeat: "daily", Priority: 3, Kind: "unplanned"},
	{Title: "Зал", Start: 420, Dur: 40, Repeat: "daily", Priority: 2, Kind: "useful"},
	{Title: "Обед", Start: 840, Dur: 60, Repeat: "daily", Priority: 3, Kind: "rest"},
	{Title: "Работа", Start: 600, Dur: 540, Pomodoro: true, Repeat: "daily", Priority: 3, Kind: "useful"},
	{Title: "Поиск работы", Effort: 120, Pomodoro: true, Repeat: "daily", Priority: 2, Kind: "useful"},
	{Title: "Английский", Effort: 60, Pomodoro: true, Repeat: "daily", Priority: 2, Kind: "useful"},
	{Title: "Слепая печать", Effort: 40, Pomodoro: true, Repeat: "daily", Priority: 3, Kind: "useful"},
	{Title: "Подготовить резюме", Effort: 50, Pomodoro: true, Repeat: "once", Resched: true, Priority: 2, Kind: "useful"},
}

// Reset wipes the tasks service and the timer and seeds the standard day in both.
func (e *Env) Reset(ctx context.Context) error {
	all, err := e.TaskList(ctx)
	if err != nil {
		return fmt.Errorf("tasks недоступен: %w", err)
	}
	for _, t := range all {
		if err := e.Do(ctx, http.MethodDelete, e.Tasks+"/api/v1/tasks/"+Str(t["id"]), nil, nil); err != nil {
			return err
		}
	}
	for i := 0; i < 5; i++ { // nested topics go child first
		var topics []Obj
		if err := e.Do(ctx, http.MethodGet, e.Tasks+"/api/v1/topics", nil, &topics); err != nil || len(topics) == 0 {
			break
		}
		for _, tp := range topics {
			_ = e.Do(ctx, http.MethodDelete, e.Tasks+"/api/v1/topics/"+Str(tp["id"]), nil, nil)
		}
	}

	if err := e.resetRecords(ctx); err != nil {
		return fmt.Errorf("записи спорта и питания: %w", err)
	}

	e.IDs = map[string]string{}
	var mirror []Obj
	for _, s := range standardDay {
		body := Obj{
			"title": s.Title, "recurrence_kind": s.Repeat, "start_date": e.Today(), "requires_pomodoro": s.Pomodoro,
			"reschedulable": s.Resched, "priority": s.Priority, "is_active": true, "activity_kind": s.Kind,
		}
		fake := Obj{"title": s.Title, "progress": "pending", "is_active": true, "priority": s.Priority, "requires_pomodoro": s.Pomodoro}
		if s.Start > 0 {
			body["start_time_minutes"], body["estimated_duration_minutes"] = s.Start, s.Dur
			fake["start_time_minutes"], fake["estimated_duration_minutes"] = s.Start, s.Dur
		} else {
			body["effort_minutes"] = s.Effort
			fake["effort_minutes"] = s.Effort
		}
		var created Obj
		if err := e.Do(ctx, http.MethodPost, e.Tasks+"/api/v1/tasks", body, &created); err != nil {
			return fmt.Errorf("seed %s: %w", s.Title, err)
		}
		e.IDs[s.Title] = Str(created["id"])
		fake["id"] = Str(created["id"])
		mirror = append(mirror, fake)
	}

	// The timer is the real pomodoro engine; its tasks are a mirror of the seeded ones with the same ids, so its
	// plan and the tasks service name the same tasks. Its day spans the whole clock day, so the plan has slots
	// whenever the scenarios run.
	reset := Obj{
		"tasks":    Obj{"tasks": mirror, "topics": []Obj{}},
		"settings": Obj{"day_start_minutes": 0, "day_end_minutes": 1439},
	}
	if err := e.Do(ctx, http.MethodPost, e.Pomodoro+"/__test/reset", reset, nil); err != nil {
		return fmt.Errorf("pomodoro недоступен: %w", err)
	}
	return nil
}
