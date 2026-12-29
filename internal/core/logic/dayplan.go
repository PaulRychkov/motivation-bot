package logic

import "github.com/PaulRychkov/motivation-bot/internal/core/models"

type PlannedTask struct {
	TaskID string `json:"task_id,omitempty"`
	Title  string `json:"title"`
	Slots  int    `json:"slots"`
}

type PlannedDay []PlannedTask

func (d PlannedDay) Slots() int {
	sum := 0
	for _, t := range d {
		sum += t.Slots
	}
	return sum
}

func (d PlannedDay) StillDue(tasks []models.DayTask) PlannedDay {
	due := map[string]bool{}
	for _, t := range tasks {
		if !droppedStatuses[t.Status] {
			due[t.TaskID], due[t.Replaces] = true, true
		}
	}
	out := make(PlannedDay, 0, len(d))
	for _, t := range d {
		if t.TaskID == "" || due[t.TaskID] {
			out = append(out, t)
		}
	}
	return out
}

func PlannedFrom(seen *models.PomodoroSummary) PlannedDay {
	if seen == nil || seen.PlanLost {
		return nil
	}
	type key struct{ id, title string }
	index := map[key]int{}
	var out PlannedDay
	for _, sl := range seen.Slots {
		if sl.Overflow {
			continue
		}
		k := key{sl.TaskID, sl.Title}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, PlannedTask{TaskID: sl.TaskID, Title: sl.Title})
		}
		out[i].Slots++
	}
	if gone := seen.Planned - out.Slots(); gone > 0 {
		return append(out, PlannedTask{Slots: gone})
	}
	if seen.Total <= seen.Done {
		return nil
	}
	return out
}
