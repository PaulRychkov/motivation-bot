package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

type toldMeasure struct {
	day                    string
	at                     time.Time
	timed, again, estimate bool
	values                 map[string]float64
}

var measureWords = []struct{ key, name, unit string }{{"weight", "вес", " кг"}, {"fat", "жир", "%"}, {"resting_hr", "пульс покоя", ""}}

func measureText(data map[string]any, keys map[string]float64) string {
	var out []string
	for _, m := range measureWords {
		if v, ok := data[m.key].(float64); ok && v > 0 && keys[m.key] > 0 {
			out = append(out, m.name+" "+figure(v)+m.unit)
		}
	}
	return strings.Join(out, ", ")
}

type keptMeasure struct {
	record tasksclient.Record
	data   map[string]any
}

func (w *Wellness) toldBefore(ctx context.Context, told toldMeasure) ([]keptMeasure, error) {
	records, err := w.tasks.Records(ctx, tasksclient.RecordBody, told.day, told.day)
	if err != nil {
		return nil, err
	}
	var out []keptMeasure
	for _, r := range records {
		var data map[string]any
		if r.Date == told.day && json.Unmarshal(r.Data, &data) == nil && data["source"] == sourceWords && measureText(data, told.values) != "" {
			out = append(out, keptMeasure{record: r, data: data})
		}
	}
	slices.SortStableFunc(out, func(a, b keptMeasure) int { return moment(b.record).Compare(moment(a.record)) })
	return out, nil
}

func moment(r tasksclient.Record) time.Time {
	if r.At == nil {
		return time.Time{}
	}
	return *r.At
}

func (w *Wellness) keepMeasure(ctx context.Context, told toldMeasure) (string, error) {
	data := map[string]any{"estimate": told.estimate, "source": sourceWords}
	for key, v := range told.values {
		data[key] = v
	}
	var earlier []keptMeasure
	if !told.again {
		found, err := w.toldBefore(ctx, told)
		if err != nil {
			return "", err
		}
		earlier = found
	}
	if len(earlier) == 0 {
		_, err := w.write(ctx, http.MethodPost, "/records/body", map[string]any{"date": told.day, "at": told.at, "data": data})
		return "Записано. ", err
	}
	last := earlier[0]
	merged := maps.Clone(last.data)
	for key, v := range told.values {
		if v > 0 {
			merged[key] = v
		}
	}
	merged["estimate"] = told.estimate
	at := last.record.At
	if told.timed || at == nil {
		at = &told.at
	}
	if _, err := w.tasks.SaveRecord(ctx, tasksclient.RecordBody, last.record.ID, tasksclient.RecordInput{Date: told.day, At: at, Data: merged}); err != nil {
		return "", err
	}
	out := fmt.Sprintf("Исправил запись %s за %s: было %s, стало %s. ", shortID(last.record.ID), dayWords(told.day), measureText(last.data, told.values), measureText(merged, told.values))
	for _, other := range earlier[1:] {
		out += fmt.Sprintf("За этот день есть ещё запись %s: %s — если она ошибочная, убери delete_record. ", shortID(other.record.ID), measureText(other.data, told.values))
	}
	return out, nil
}

func namedGoal(list []goalView, ref string, patch map[string]any) (*goalView, error) {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#№"))
	title, _ := patch["title"].(string)
	metric, _ := patch["metric"].(string)
	area, _ := patch["area"].(string)
	at := slices.IndexFunc(list, func(g goalView) bool {
		if ref != "" {
			return len(ref) >= refLeast && strings.HasPrefix(g.ID, ref)
		}
		return title != "" && strings.EqualFold(g.Goal.Title, title) && g.Goal.Status == "active"
	})
	if at < 0 {
		if ref != "" {
			return nil, fmt.Errorf("цели %s нет, номера показывает list_goals", ref)
		}
		for _, g := range list {
			if metric != "" && g.Goal.Metric == metric && g.Goal.Status == "active" {
				return nil, fmt.Errorf("по %s уже есть активная цель %s «%s»: передай goal с её номером, чтобы изменить её", metric, shortID(g.ID), g.Goal.Title)
			}
		}
		return nil, nil
	}
	found := list[at]
	for _, field := range []struct{ told, kept string }{{metric, found.Goal.Metric}, {area, found.Goal.Area}} {
		if field.told != "" && field.kept != "" && field.told != field.kept {
			return nil, fmt.Errorf("цель %s «%s» про другое (%s, а не %s), её не переписывай. Новую цель заводи без goal; эту меняй, только если он сам от неё отказался (status dropped)",
				shortID(found.ID), found.Goal.Title, field.kept, field.told)
		}
	}
	return &found, nil
}

func (g goal) headline() string {
	text := g.Title
	if g.Target != nil {
		text += ": нужно " + figure(*g.Target) + g.Unit
	}
	if g.Deadline != "" {
		text += ", срок " + g.Deadline
	}
	if status := cmp.Or(g.Status, "active"); status != "active" {
		text += " [" + status + "]"
	}
	return text
}

func otherGoals(list []goalView, saved string) string {
	var out []string
	for _, g := range list {
		if g.ID != saved && g.Goal.Status == "active" {
			out = append(out, shortID(g.ID)+" "+g.Goal.headline())
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "\nОстальные активные цели, их не менял: " + strings.Join(out, "; ") + "."
}
