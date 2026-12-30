package models

import (
	"time"

	"gorm.io/datatypes"
)

type MealEstimate struct {
	ChatID      int64          `gorm:"primaryKey;autoIncrement:false" json:"chat_id"`
	Record      string         `gorm:"primaryKey" json:"record"`
	Date        string         `gorm:"not null" json:"date"`
	Title       string         `gorm:"not null" json:"title"`
	State       datatypes.JSON `gorm:"not null" json:"-"`
	FirstKcal   float64        `gorm:"not null" json:"first_kcal"`
	CurrentKcal float64        `gorm:"not null" json:"current_kcal"`
	LowerKcal   float64        `gorm:"not null" json:"lower_kcal"`
	UpperKcal   float64        `gorm:"not null" json:"upper_kcal"`
	Closed      bool           `gorm:"not null" json:"closed"`
	Revised     bool           `gorm:"not null" json:"revised"`
	RecordedAt  time.Time      `gorm:"not null" json:"recorded_at"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

type Macros struct {
	Kcal    float64 `json:"kcal"`
	Protein float64 `json:"protein"`
	Fat     float64 `json:"fat"`
	Carbs   float64 `json:"carbs"`
}

type MealRow struct {
	Name      string  `json:"name"`
	Grams     float64 `json:"grams"`
	Estimated bool    `json:"estimated"`
	Kcal      float64 `json:"kcal"`
}

type MealReviseItem struct {
	Name    string  `json:"name"`
	Verdict string  `json:"verdict,omitempty"`
	Grams   float64 `json:"grams,omitempty"`
	Remove  bool    `json:"remove,omitempty"`

	Amount    string             `json:"amount,omitempty"`
	Generic   string             `json:"generic,omitempty"`
	Brand     string             `json:"brand,omitempty"`
	Label     ProductLabel       `json:"label,omitzero"`
	Per100    map[string]float64 `json:"per_100,omitempty"`
	Appraisal *Appraisal         `json:"appraisal,omitempty"`
}

type MealLine struct {
	Name    string   `json:"name"`
	Brand   string   `json:"brand,omitempty"`
	Said    string   `json:"said,omitempty"`
	Flags   []string `json:"flags,omitempty"`
	Grams   float64  `json:"grams"`
	Kcal    float64  `json:"kcal"`
	Protein float64  `json:"protein"`
	Fat     float64  `json:"fat"`
	Carbs   float64  `json:"carbs"`
	Basis   string   `json:"basis"`

	Low       float64            `json:"low,omitempty"`
	High      float64            `json:"high,omitempty"`
	Weighed   bool               `json:"weighed,omitempty"`
	Appraised bool               `json:"appraised,omitempty"`
	Label     ProductLabel       `json:"label,omitzero"`
	Per100    map[string]float64 `json:"per_100,omitempty"`
	Cafe      bool               `json:"cafe,omitempty"`
	Known     *KnownDish         `json:"known,omitempty"`
	Item      *MealItem          `json:"item,omitempty"`
}

type KnownDish struct {
	Date    string  `json:"date"`
	Said    string  `json:"said,omitempty"`
	Brand   string  `json:"brand,omitempty"`
	Grams   float64 `json:"grams"`
	Kcal    float64 `json:"kcal"`
	Weighed bool    `json:"weighed,omitempty"`
	Judged  bool    `json:"judged,omitempty"`

	Appraisal *Appraisal   `json:"appraisal,omitempty"`
	Label     ProductLabel `json:"label,omitzero"`
	Flags     []string     `json:"flags,omitempty"`
	Generic   string       `json:"generic,omitempty"`
}

type MealRevise struct {
	Meal      string           `json:"meal,omitempty"`
	Verdict   string           `json:"verdict,omitempty"`
	TotalKcal float64          `json:"total_kcal,omitempty"`
	Items     []MealReviseItem `json:"items,omitempty"`
}

type MealRevision struct {
	Record string    `json:"record"`
	Number string    `json:"number"`
	Title  string    `json:"title"`
	Before Macros    `json:"before"`
	After  Macros    `json:"after"`
	Rows   []MealRow `json:"rows"`
	Answer string    `json:"answer"`
	Card   string    `json:"card"`

	Date    string    `json:"date"`
	Deleted bool      `json:"deleted,omitempty"`
	Beside  []DayMeal `json:"beside,omitempty"`
}

type EstimateVerdict struct {
	Verdict string    `json:"verdict"`
	Item    string    `json:"item,omitempty"`
	Grams   float64   `json:"grams,omitempty"`
	Before  float64   `json:"before"`
	After   float64   `json:"after"`
	At      time.Time `json:"at"`
}

type OpenEstimate struct {
	Record     string            `json:"record"`
	Number     string            `json:"number"`
	Date       string            `json:"date"`
	RecordedAt time.Time         `json:"recorded_at"`
	MadeAt     time.Time         `json:"made_at"`
	RevisedAt  time.Time         `json:"revised_at"`
	Title      string            `json:"title"`
	Kcal       float64           `json:"kcal"`
	Protein    float64           `json:"protein"`
	Fat        float64           `json:"fat"`
	Carbs      float64           `json:"carbs"`
	FirstKcal  float64           `json:"first_kcal"`
	Verdicts   []EstimateVerdict `json:"verdicts"`
	Closed     bool              `json:"closed"`
	Lines      []MealLine        `json:"lines,omitempty"`
	Beside     []DayMeal         `json:"beside,omitempty"`
}
