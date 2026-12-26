package models

import "strings"

type FoodWords struct {
	Words  string `json:"words"`
	Odd    string `json:"odd"`
	Food   string `json:"food"`
	Amount string `json:"amount"`
	Brand  string `json:"brand"`
	Drink  bool   `json:"drink"`
}

const (
	WayLess = "less"
	WayMore = "more"
)

type FoodWay struct {
	Food string `json:"food"`
	Way  string `json:"way"`
}

type MealWays struct {
	All   string    `json:"all"`
	Foods []FoodWay `json:"foods"`
}

type MissedFood struct {
	FoodWords
	After   int
	Instead int
}

type FoodCheck struct {
	Missed []MissedFood
	Wrong  []string
}

func (f FoodWords) String() string {
	out := "«" + f.Words + "» — " + f.Food
	if f.Amount != "" {
		out += " [количество: " + f.Amount + "]"
	}
	if f.Brand != "" {
		out += " [марка: " + f.Brand + "]"
	}
	if f.Odd != "" {
		out += "; " + f.Odd
	}
	return out
}

func FoodWordsText(foods []FoodWords) string {
	var b strings.Builder
	for _, food := range foods {
		b.WriteString("- " + food.String() + "\n")
	}
	return b.String()
}
