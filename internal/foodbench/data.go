package foodbench

import (
	"encoding/base64"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Truth struct {
	Mass    float64 `json:"mass_g"`
	Kcal    float64 `json:"kcal"`
	Protein float64 `json:"protein_g"`
	Fat     float64 `json:"fat_g"`
	Carbs   float64 `json:"carb_g"`
}

type Dish struct {
	ID          string
	Truth       Truth
	Ingredients string
	Image       string
}

var requiredColumns = []string{"dish_id", "mass_g", "kcal", "protein_g", "fat_g", "carb_g"}

var imageExtensions = []string{".png", ".jpg", ".jpeg"}

func ReadDishes(tsvPath, imageDir string) ([]Dish, error) {
	file, err := os.Open(tsvPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return parseDishes(file, imageDir)
}

func parseDishes(r io.Reader, imageDir string) ([]Dish, error) {
	reader := csv.NewReader(r)
	reader.Comma = '\t'
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("заголовок таблицы: %w", err)
	}
	column := map[string]int{}
	for i, name := range header {
		column[strings.ToLower(strings.TrimSpace(name))] = i
	}
	for _, name := range requiredColumns {
		if _, ok := column[name]; !ok {
			return nil, fmt.Errorf("в таблице нет столбца %s", name)
		}
	}
	var dishes []Dish
	for line := 2; ; line++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("строка %d: %w", line, err)
		}
		get := func(name string) string {
			i, ok := column[name]
			if !ok || i >= len(record) {
				return ""
			}
			return strings.TrimSpace(record[i])
		}
		id := get("dish_id")
		if id == "" {
			continue
		}
		dish := Dish{ID: id, Ingredients: get("ingredients_g"), Image: findImage(imageDir, id)}
		numbers := []*float64{&dish.Truth.Mass, &dish.Truth.Kcal, &dish.Truth.Protein, &dish.Truth.Fat, &dish.Truth.Carbs}
		for i, name := range requiredColumns[1:] {
			v, perr := strconv.ParseFloat(strings.ReplaceAll(get(name), ",", "."), 64)
			if perr != nil {
				return nil, fmt.Errorf("строка %d, %s: %w", line, name, perr)
			}
			*numbers[i] = v
		}
		dishes = append(dishes, dish)
	}
	return dishes, nil
}

func findImage(dir, id string) string {
	if dir == "" || strings.ContainsAny(id, `/\`) {
		return ""
	}
	for _, ext := range imageExtensions {
		path := filepath.Join(dir, id+ext)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

func ImageData(path string) (string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	mime := "image/png"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body), nil
}
