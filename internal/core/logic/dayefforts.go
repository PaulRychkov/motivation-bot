package logic

import (
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const untouchedShare = 0.1

type EffortLine struct {
	Title  string `json:"title"`
	Done   int    `json:"done_minutes"`
	Goal   int    `json:"goal_minutes"`
	Closed bool   `json:"closed"`

	ByPomodoro bool `json:"by_pomodoro,omitempty"`
}

func (e EffortLine) share() float64 {
	switch {
	case e.Closed:
		return 1
	case e.Goal <= 0:
		return 0
	}
	return min(float64(e.Done)/float64(e.Goal), 1)
}

func (e EffortLine) untouched() bool {
	return !e.Closed && e.share() < untouchedShare
}

func effortLines(tasks []models.DayTask, laptop *LaptopReport) []EffortLine {
	worked := map[string]int{}
	if laptop != nil {
		for _, a := range laptop.Activities {
			if LaptopActivityClass(a.Kind, a.Category) == ClassProductive {
				worked[normalizeName(a.Activity)] += a.Seconds
			}
		}
	}
	out := []EffortLine{}
	for _, t := range tasks {
		if t.Kind != models.DayTaskEffort || droppedStatuses[t.Status] {
			continue
		}
		seen := roundMinutes(worked[normalizeName(t.Title)])
		line := EffortLine{
			Title:      t.Title,
			Goal:       t.EffortMinutes,
			Done:       max(t.ProgressMinutes, seen),
			ByPomodoro: t.ProgressMinutes > seen,
		}
		line.Closed = t.Status == "completed" || (line.Goal > 0 && line.Done >= line.Goal)
		out = append(out, line)
	}
	return out
}
