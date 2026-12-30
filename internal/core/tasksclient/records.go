package tasksclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	RecordProgram = "program"
	RecordWorkout = "workout"
	RecordMeal    = "meal"
	RecordBody    = "body"

	WorkoutConfirmed = "confirmed"
	WorkoutSkipped   = "skipped"
	WorkoutMeasured  = "measured"

	SetWarmup = "warmup"
	SetWork   = "work"
	SetMax    = "max"
)

var ErrRejected = errors.New("запись не принята")

type Record struct {
	ID   string          `json:"id"`
	Kind string          `json:"kind"`
	Date string          `json:"date"`
	At   *time.Time      `json:"at"`
	Data json.RawMessage `json:"data"`
}

type RecordInput struct {
	Date string     `json:"date,omitempty"`
	At   *time.Time `json:"at,omitempty"`
	Data any        `json:"data"`
}

type Set struct {
	Weight float64 `json:"weight"`
	Reps   int     `json:"reps"`
	Kind   string  `json:"kind,omitempty"`
}

type DoneExercise struct {
	Name    string  `json:"name"`
	Sets    int     `json:"sets"`
	Weight  float64 `json:"weight,omitempty"`
	Reps    int     `json:"reps,omitempty"`
	BySet   []Set   `json:"by_set,omitempty"`
	Partial bool    `json:"partial,omitempty"`
	Note    string  `json:"note,omitempty"`
}

type DoneGroup struct {
	Name        string         `json:"name"`
	Order       int            `json:"order"`
	Skipped     bool           `json:"skipped,omitempty"`
	PlannedSets int            `json:"planned_sets,omitempty"`
	Sets        int            `json:"sets"`
	Exercises   []DoneExercise `json:"exercises"`
	Partial     bool           `json:"partial,omitempty"`
	Note        string         `json:"note,omitempty"`
}

type Workout struct {
	Title      string      `json:"title"`
	Type       string      `json:"type"`
	Status     string      `json:"status"`
	ProgramID  string      `json:"program_id"`
	ProgramDay *int        `json:"program_day"`
	StartedAt  *time.Time  `json:"started_at"`
	EndedAt    *time.Time  `json:"ended_at"`
	Source     string      `json:"source,omitempty"`
	Groups     []DoneGroup `json:"groups"`
	Note       string      `json:"note,omitempty"`
}

type PlannedExercise struct {
	Name   string  `json:"name"`
	Sets   int     `json:"sets"`
	Reps   string  `json:"reps"`
	Weight float64 `json:"weight"`
}

type PlannedGroup struct {
	Name      string            `json:"name"`
	Sets      int               `json:"sets"`
	Exercises []PlannedExercise `json:"exercises"`
}

type ProgramDay struct {
	Title  string         `json:"title"`
	Groups []PlannedGroup `json:"groups"`
}

type Program struct {
	Title string       `json:"title"`
	Days  []ProgramDay `json:"days"`
}

type PlannedWorkout struct {
	Date       string `json:"date"`
	ProgramID  string `json:"program_id"`
	ProgramDay int    `json:"program_day"`
	Title      string `json:"title"`
}

type SportSummary struct {
	Program *Record          `json:"program"`
	Planned []PlannedWorkout `json:"planned"`
}

type LastResult struct {
	Date   string  `json:"date"`
	Weight float64 `json:"weight"`
	Reps   int     `json:"reps"`
}

type KnownExercise struct {
	Name  string      `json:"name"`
	Times int         `json:"times"`
	Last  *LastResult `json:"last"`
}

type ExerciseGroup struct {
	Group     string          `json:"group"`
	Times     int             `json:"times"`
	Exercises []KnownExercise `json:"exercises"`
}

type FoodItem struct {
	Name      string             `json:"name"`
	Grams     float64            `json:"grams"`
	FoodID    string             `json:"food_id,omitempty"`
	Basis     string             `json:"basis,omitempty"`
	Estimated bool               `json:"estimated,omitempty"`
	Approx    bool               `json:"approx,omitempty"`
	Nutrients map[string]float64 `json:"nutrients"`
}

type Meal struct {
	Title  string             `json:"title"`
	Kind   string             `json:"kind"`
	Items  []FoodItem         `json:"items"`
	Total  map[string]float64 `json:"total,omitempty"`
	Photo  string             `json:"photo,omitempty"`
	Source string             `json:"source,omitempty"`
	Note   string             `json:"note,omitempty"`

	Verdict *PortionVerdict `json:"verdict,omitempty"`
}

type PortionVerdict struct {
	Value string    `json:"value"`
	At    time.Time `json:"at"`
}

type Body struct {
	Weight float64 `json:"weight"`
	Fat    float64 `json:"fat"`
	Source string  `json:"source"`
}

func (b Body) Words() string {
	var parts []string
	if b.Weight > 0 {
		parts = append(parts, "вес "+strconv.FormatFloat(b.Weight, 'f', -1, 64)+" кг")
	}
	if b.Fat > 0 {
		parts = append(parts, "жир "+strconv.FormatFloat(b.Fat, 'f', -1, 64)+"%")
	}
	return strings.Join(parts, ", ")
}

type ScorePart struct {
	Key    string   `json:"key"`
	Title  string   `json:"title"`
	Points float64  `json:"points"`
	Max    float64  `json:"max"`
	Fact   *float64 `json:"fact"`
	Target float64  `json:"target"`
	Unit   string   `json:"unit"`
}

type Rating struct {
	Score      *float64    `json:"score"`
	ScoreWord  string      `json:"score_word,omitempty"`
	ScoreParts []ScorePart `json:"score_parts,omitempty"`
	ScoreNote  string      `json:"score_note,omitempty"`
}

type DayFood struct {
	Date  string             `json:"date"`
	Meals int                `json:"meals"`
	Total map[string]float64 `json:"total"`
	Rating
}

type Nutrition struct {
	Targets struct {
		Values map[string]float64 `json:"values"`
	} `json:"targets"`
	Days []DayFood `json:"days"`
	Rating
}

type Dish struct {
	Title string             `json:"title"`
	Total map[string]float64 `json:"total"`
	Items []FoodItem         `json:"items"`
	Photo string             `json:"photo"`
}

type FoodPortion struct {
	Name  string  `json:"name"`
	Grams float64 `json:"grams"`
}

type Food struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	English  string             `json:"english,omitempty"`
	Match    float64            `json:"match"`
	Per100   map[string]float64 `json:"per_100"`
	Portions []FoodPortion      `json:"portions,omitempty"`
}

type MeasuredWorkout struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"`
	Subtype   string     `json:"subtype,omitempty"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Source    string     `json:"source,omitempty"`

	Calories     int `json:"calories,omitempty"`
	AvgHeartRate int `json:"avg_heart_rate,omitempty"`
	MaxHeartRate int `json:"max_heart_rate,omitempty"`
}

func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", path, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+"/api/v1"+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tasks %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read tasks response: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %s", ErrRejected, string(raw))
	case resp.StatusCode >= http.StatusMultipleChoices:
		return fmt.Errorf("tasks %s %s: %s", path, resp.Status, string(raw))
	case out == nil || len(raw) == 0:
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("parse tasks %s: %w", path, err)
	}
	return nil
}

func (c *Client) Records(ctx context.Context, kind, from, to string) ([]Record, error) {
	var out []Record
	err := c.call(ctx, http.MethodGet, "/records/"+kind+"?"+url.Values{"from": {from}, "to": {to}}.Encode(), nil, &out)
	return out, err
}

func (c *Client) Record(ctx context.Context, kind, id string) (Record, error) {
	var out Record
	err := c.call(ctx, http.MethodGet, "/records/"+kind+"/"+url.PathEscape(id), nil, &out)
	return out, err
}

func (c *Client) Nutrition(ctx context.Context, from, to string) (Nutrition, error) {
	var out Nutrition
	err := c.call(ctx, http.MethodGet, "/nutrition/overview?"+url.Values{"from": {from}, "to": {to}}.Encode(), nil, &out)
	return out, err
}

func (c *Client) SaveRecord(ctx context.Context, kind, id string, in RecordInput) (Record, error) {
	var out Record
	err := c.call(ctx, http.MethodPut, "/records/"+kind+"/"+id, in, &out)
	return out, err
}

func (c *Client) DeleteRecord(ctx context.Context, kind, id string) error {
	return c.call(ctx, http.MethodDelete, "/records/"+kind+"/"+id, nil, nil)
}

func (c *Client) Features(ctx context.Context) (map[string]bool, error) {
	var list []struct {
		Key    string `json:"key"`
		Active bool   `json:"active"`
	}
	if err := c.call(ctx, http.MethodGet, "/features", nil, &list); err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, f := range list {
		out[f.Key] = f.Active
	}
	return out, nil
}

func (c *Client) SportSummary(ctx context.Context) (SportSummary, error) {
	var out SportSummary
	err := c.call(ctx, http.MethodGet, "/sport/summary", nil, &out)
	return out, err
}

func (c *Client) Exercises(ctx context.Context) ([]ExerciseGroup, error) {
	var out []ExerciseGroup
	err := c.call(ctx, http.MethodGet, "/sport/exercises", nil, &out)
	return out, err
}

func (c *Client) Measure(ctx context.Context, in MeasuredWorkout) (Record, error) {
	var out Record
	err := c.call(ctx, http.MethodPost, "/sport/measured", in, &out)
	return out, err
}

func (c *Client) Dishes(ctx context.Context, order string, limit int) ([]Dish, error) {
	var out []Dish
	err := c.call(ctx, http.MethodGet, "/nutrition/dishes?"+url.Values{"order": {order}, "limit": {strconv.Itoa(limit)}}.Encode(), nil, &out)
	return out, err
}

func (c *Client) Foods(ctx context.Context, query string, limit int) ([]Food, error) {
	var out []Food
	err := c.call(ctx, http.MethodGet, "/nutrition/foods?"+url.Values{"q": {query}, "limit": {strconv.Itoa(limit)}}.Encode(), nil, &out)
	return out, err
}
