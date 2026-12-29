package models

import (
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type WorkoutTold struct {
	Record    string                  `json:"record,omitempty"`
	Date      string                  `json:"date,omitempty"`
	Title     string                  `json:"title,omitempty"`
	Type      string                  `json:"type,omitempty"`
	NotDone   bool                    `json:"not_done,omitempty"`
	Whole     bool                    `json:"whole,omitempty"`
	StartedAt *time.Time              `json:"started_at,omitempty"`
	EndedAt   *time.Time              `json:"ended_at,omitempty"`
	Groups    []tasksclient.DoneGroup `json:"groups,omitempty"`
	Remove    []string                `json:"remove,omitempty"`
	ByPlan    []string                `json:"by_plan,omitempty"`
	Note      *string                 `json:"note,omitempty"`
}

type WorkoutMove struct {
	Record string `json:"record,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to"`
}

type WorkoutState struct {
	Record string              `json:"record"`
	Date   string              `json:"date"`
	Data   tasksclient.Workout `json:"data"`
}

type WorkoutSaved struct {
	Before  *WorkoutState `json:"before,omitempty"`
	After   WorkoutState  `json:"after"`
	Left    *WorkoutState `json:"left,omitempty"`
	Program string        `json:"program,omitempty"`
	Untold  []string      `json:"untold,omitempty"`
}
