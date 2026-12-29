package models

import (
	"time"

	"gorm.io/datatypes"
)

type BrandFood struct {
	Key        string                      `gorm:"column:key;primaryKey" json:"key"`
	Brand      string                      `gorm:"not null" json:"brand"`
	Product    string                      `gorm:"not null" json:"product"`
	Title      string                      `gorm:"not null" json:"title"`
	Kcal       float64                     `gorm:"not null" json:"kcal"`
	Protein    float64                     `gorm:"not null" json:"protein"`
	Fat        float64                     `gorm:"not null" json:"fat"`
	Carbs      float64                     `gorm:"not null" json:"carbs"`
	Fiber      float64                     `gorm:"not null" json:"fiber"`
	Alcohol    float64                     `gorm:"not null" json:"alcohol"`
	PackGrams  float64                     `gorm:"not null" json:"pack_grams"`
	PieceGrams float64                     `gorm:"not null" json:"piece_grams"`
	Pieces     int                         `gorm:"not null" json:"pieces"`
	Serving    string                      `gorm:"not null" json:"serving"`
	Sought     bool                        `gorm:"not null" json:"sought"`
	Source     string                      `gorm:"not null" json:"source"`
	Sources    datatypes.JSONSlice[string] `gorm:"not null" json:"sources"`
	Missing    bool                        `gorm:"not null" json:"missing"`
	FoundAt    time.Time                   `gorm:"not null" json:"found_at"`
}

func (BrandFood) TableName() string { return "brand_foods" }
