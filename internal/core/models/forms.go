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
	Record string    `json:"record,omitempty"`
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
	Token    string     `json:"token,omitempty"`
	Record   string     `json:"record,omitempty"`
	Kind     string     `json:"kind,omitempty"`
	WholeDay bool       `json:"whole_day,omitempty"`
	Title    string     `json:"title,omitempty"`
	Note     string     `json:"note,omitempty"`
	Photo    string     `json:"photo,omitempty"`
	Date     string     `json:"date,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	Items    []MealItem `json:"items,omitempty"`
}

type ProductLabel struct {
	Title  string  `json:"title,omitempty"`
	Pack   float64 `json:"pack,omitempty"`
	Piece  float64 `json:"piece,omitempty"`
	Pieces float64 `json:"pieces,omitempty"`
	Source string  `json:"source,omitempty"`
	Sized  bool    `json:"sized,omitempty"`
}

type Appraisal struct {
	Grams   float64  `json:"grams"`
	Low     float64  `json:"low,omitempty"`
	High    float64  `json:"high,omitempty"`
	Kcal    float64  `json:"kcal"`
	Protein float64  `json:"protein"`
	Fat     float64  `json:"fat"`
	Carbs   float64  `json:"carbs"`
	Fiber   float64  `json:"fiber,omitempty"`
	Alcohol float64  `json:"alcohol,omitempty"`
	Why     string   `json:"why,omitempty"`
	Source  string   `json:"source,omitempty"`
	Weighed bool     `json:"weighed,omitempty"`
	Named   []string `json:"named,omitempty"`

	WeightFrom string  `json:"weight_from,omitempty"`
	WholeOne   float64 `json:"whole_one,omitempty"`
	FoodFrom   string  `json:"food_from,omitempty"`
}

type MealItem struct {
	Name      string             `json:"name"`
	English   string             `json:"english,omitempty"`
	Brand     string             `json:"brand,omitempty"`
	Amount    string             `json:"amount,omitempty"`
	Addition  bool               `json:"addition,omitempty"`
	Cafe      bool               `json:"cafe,omitempty"`
	Label     ProductLabel       `json:"label,omitzero"`
	Grams     float64            `json:"grams,omitempty"`
	Count     float64            `json:"count,omitempty"`
	Group     string             `json:"group,omitempty"`
	State     string             `json:"state,omitempty"`
	Flags     []string           `json:"flags,omitempty"`
	Guess     float64            `json:"guess,omitempty"`
	GuessLow  float64            `json:"guess_low,omitempty"`
	GuessHigh float64            `json:"guess_high,omitempty"`
	PieceG    float64            `json:"piece_g,omitempty"`
	PackG     float64            `json:"pack_g,omitempty"`
	Food      string             `json:"food,omitempty"`
	Generic   string             `json:"generic,omitempty"`
	Per100    map[string]float64 `json:"per_100,omitempty"`
	Appraisal *Appraisal         `json:"appraisal,omitempty"`
}
