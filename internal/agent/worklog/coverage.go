package worklog

import (
	"encoding/json"
	"sort"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
)

func Gaps(defs []openrouter.Tool) []string {
	var gaps []string
	for _, def := range defs {
		name := def.Function.Name
		if spec, known := specs[name]; !known || spec.title == nil {
			gaps = append(gaps, name+": нет заголовка")
		}
		var schema any
		raw, _ := json.Marshal(def.Function.Parameters)
		_ = json.Unmarshal(raw, &schema)
		gaps = append(gaps, schemaGaps(name, schema)...)
	}
	return gaps
}

func schemaGaps(tool string, schema any) []string {
	node, ok := schema.(map[string]any)
	if !ok {
		return nil
	}
	props, _ := node["properties"].(map[string]any)
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var gaps []string
	for _, key := range keys {
		if !hasLabel(tool, key) {
			gaps = append(gaps, tool+": нет подписи для аргумента "+key)
		}
		if tool != "open_skill" {
			gaps = append(gaps, enumGaps(tool, key, props[key])...)
		}
		gaps = append(gaps, schemaGaps(tool, props[key])...)
	}
	return append(gaps, schemaGaps(tool, node["items"])...)
}

func enumGaps(tool, key string, schema any) []string {
	node, ok := schema.(map[string]any)
	if !ok {
		return nil
	}
	if items, isArray := node["items"]; isArray {
		return enumGaps(tool, key, items)
	}
	values, _ := node["enum"].([]any)
	if len(values) == 0 {
		return nil
	}
	if !enumArgs[key] {
		return []string{tool + ": аргумент " + key + " с перечнем значений не переводится на русский"}
	}
	var gaps []string
	for _, v := range values {
		if value, isText := v.(string); isText {
			if _, known := valueWord(tool, value); !known {
				gaps = append(gaps, tool+": нет слова для значения "+value+" аргумента "+key)
			}
		}
	}
	return gaps
}
