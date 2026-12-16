package models

import (
	"time"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type FormCard struct {
	ID     uuid.UUID `json:"id"`
	Kind   string    `json:"kind"`
	Status string    `json:"status"`
	View   any       `json:"view"`
	Text   string    `json:"text"`
	Answer string    `json:"answer,omitempty"`
}

type FormOpening struct {
	Kind    string         `json:"kind"`
	RunID   *uuid.UUID     `json:"run_id,omitempty"`
	Choice  *ChoiceRequest `json:"choice,omitempty"`
	Workout *WorkoutReport `json:"workout,omitempty"`
	Meal    *MealReport    `json:"meal,omitempty"`
}

type ChoiceRequest struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Multiple bool     `json:"multiple,omitempty"`
}

type WorkoutReport struct {
	Date      string                  `json:"date,omitempty"`
	Record    string                  `json:"record,omitempty"`
	NotDone   bool                    `json:"not_done,omitempty"`
	AsPlanned bool                    `json:"as_planned,omitempty"`
	Ask       bool                    `json:"ask,omitempty"`
	StartedAt *time.Time              `json:"started_at,omitempty"`
	EndedAt   *time.Time              `json:"ended_at,omitempty"`
	Groups    []tasksclient.DoneGroup `json:"groups,omitempty"`
}

type MealReport struct {
	Token  string     `json:"token,omitempty"`
	Record string     `json:"record,omitempty"`
	Kind   string     `json:"kind,omitempty"`
	Title  string     `json:"title,omitempty"`
	Note   string     `json:"note,omitempty"`
	Photo  string     `json:"photo,omitempty"`
	At     *time.Time `json:"at,omitempty"`
	Items  []MealItem `json:"items,omitempty"`
}

type MealItem struct {
	Name      string             `json:"name"`
	Amount    string             `json:"amount,omitempty"`
	Grams     float64            `json:"grams,omitempty"`
	Count     float64            `json:"count,omitempty"`
	Group     string             `json:"group,omitempty"`
	State     string             `json:"state,omitempty"`
	Flags     []string           `json:"flags,omitempty"`
	Guess     float64            `json:"guess,omitempty"`
	GuessLow  float64            `json:"guess_low,omitempty"`
	GuessHigh float64            `json:"guess_high,omitempty"`
	Food      string             `json:"food,omitempty"`
	Per100    map[string]float64 `json:"per_100,omitempty"`
}
