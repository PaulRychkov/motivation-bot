package foodbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	ArmDirect = "direct"
	ArmVolume = "volume"
	ArmFused  = "fused"
)

var Arms = []string{ArmDirect, ArmVolume, ArmFused}

var armTitles = map[string]string{ArmDirect: "прямая оценка модели", ArmVolume: "объём с плотностью", ArmFused: "слияние"}

type Value struct {
	Mid  float64 `json:"mid"`
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

type Measures struct {
	Mass    Value `json:"mass_g"`
	Kcal    Value `json:"kcal"`
	Protein Value `json:"protein_g"`
	Fat     Value `json:"fat_g"`
	Carbs   Value `json:"carb_g"`
}

type Row struct {
	Dish     string              `json:"dish_id"`
	Truth    Truth               `json:"truth"`
	Arms     map[string]Measures `json:"arms,omitempty"`
	Items    int                 `json:"items"`
	Requests int                 `json:"requests"`
	Cached   int                 `json:"cached"`
	Notes    []string            `json:"notes,omitempty"`
	Error    string              `json:"error,omitempty"`
	At       time.Time           `json:"at"`
}

func (r Row) Done() bool { return r.Error == "" && len(r.Arms) > 0 }

type Store struct{ Path string }

func (s Store) Load() (map[string]Row, error) {
	rows := map[string]Row{}
	if s.Path == "" {
		return rows, nil
	}
	file, err := os.Open(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		var row Row
		if json.Unmarshal(scanner.Bytes(), &row) != nil || row.Dish == "" {
			continue
		}
		rows[row.Dish] = row
	}
	return rows, scanner.Err()
}

func (s Store) Append(row Row) error {
	if s.Path == "" {
		return nil
	}
	line, err := json.Marshal(row)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(s.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := file.Write(append(line, '\n')); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

type RawStore struct{ Dir string }

type rawFile struct {
	Dish    string   `json:"dish_id"`
	Replies []string `json:"replies"`
}

func (s RawStore) path(dish string) (string, error) {
	if dish == "" || dish != filepath.Base(dish) || strings.Contains(dish, "..") {
		return "", fmt.Errorf("недопустимый идентификатор блюда %q", dish)
	}
	return filepath.Join(s.Dir, dish+".json"), nil
}

func (s RawStore) Save(dish string, replies []string) error {
	if s.Dir == "" || len(replies) == 0 {
		return nil
	}
	path, err := s.path(dish)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(rawFile{Dish: dish, Replies: replies}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o644)
}

func (s RawStore) Load(dish string) ([]string, error) {
	if s.Dir == "" {
		return nil, nil
	}
	path, err := s.path(dish)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var raw rawFile
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return raw.Replies, nil
}
