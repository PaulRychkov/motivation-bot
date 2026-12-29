package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const sourceRecords = "записи в приложении"

func (a *App) journalRecords(ctx context.Context, loc *time.Location, from, to time.Time, entries []models.JournalEntry) []models.JournalEntry {
	first, last := logic.LocalDate(from.AddDate(0, 0, -1), loc), logic.LocalDate(to, loc)
	for _, kind := range []string{tasksclient.RecordWorkout, tasksclient.RecordMeal, tasksclient.RecordBody} {
		records, err := a.Tasks.Records(ctx, kind, first, last)
		if err != nil {
			a.Log.Warn("журнал: записи спорта и питания", zap.String("kind", kind), zap.Error(err))
			return entries
		}
		for _, r := range records {
			switch kind {
			case tasksclient.RecordWorkout:
				entries = withWorkout(entries, r, from, to)
			default:
				if e, ok := recordEntry(r); ok && !e.At.Before(from) && e.At.Before(to) {
					entries = append(entries, e)
				}
			}
		}
	}
	logic.SortJournal(entries)
	return entries
}

func recordEntry(r tasksclient.Record) (models.JournalEntry, bool) {
	if r.At == nil {
		return models.JournalEntry{}, false
	}
	if r.Kind == tasksclient.RecordBody {
		var m tasksclient.Body
		if json.Unmarshal(r.Data, &m) != nil {
			return models.JournalEntry{}, false
		}
		return models.JournalEntry{Kind: logic.JournalBody, At: *r.At, Title: m.Words(), Source: firstOf(m.Source, sourceRecords)}, m.Words() != ""
	}
	var m tasksclient.Meal
	if json.Unmarshal(r.Data, &m) != nil || m.Title == "" {
		return models.JournalEntry{}, false
	}
	title := m.Title
	for _, k := range forms.MealKinds {
		if k.Key == m.Kind {
			title = k.Title + ": " + title
		}
	}
	return models.JournalEntry{Kind: logic.JournalMeal, At: *r.At, Title: title, Detail: foodWords(m.Total), Source: firstOf(m.Source, sourceRecords)}, true
}

func foodWords(total map[string]float64) string {
	var parts []string
	for _, n := range []struct{ key, name, unit string }{{"kcal", "", " ккал"}, {"protein", "белок ", " г"}, {"fat", "жиры ", " г"}, {"carbs", "углеводы ", " г"}} {
		if v, ok := total[n.key]; ok {
			parts = append(parts, n.name+strconv.Itoa(int(math.Round(v)))+n.unit)
		}
	}
	return strings.Join(parts, ", ")
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func withWorkout(entries []models.JournalEntry, r tasksclient.Record, from, to time.Time) []models.JournalEntry {
	w, err := decodeWorkout(r)
	if err != nil || w.StartedAt == nil || w.Status == tasksclient.WorkoutSkipped {
		return entries
	}
	done := groupsWords(w.Groups)
	for i, e := range entries {
		if e.Kind == logic.JournalWorkout && !e.At.After(endOf(w)) && e.End != nil && e.End.After(*w.StartedAt) {
			if done != "" {
				entries[i].Detail = joinWords(entries[i].Detail, done)
			}
			return entries
		}
	}
	if !w.StartedAt.Before(to) || !endOf(w).After(from) {
		return entries
	}
	e := models.JournalEntry{Kind: logic.JournalWorkout, At: *w.StartedAt, End: w.EndedAt, Title: "тренировка", Detail: done, Source: "со слов Павла"}
	if w.Title != "" {
		e.Title += ": " + w.Title
	}
	return append(entries, e)
}

func endOf(w tasksclient.Workout) time.Time {
	if w.EndedAt != nil {
		return *w.EndedAt
	}
	return w.StartedAt.Add(time.Hour)
}

func joinWords(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

func groupsWords(groups []tasksclient.DoneGroup) string {
	var out []string
	for _, g := range groups {
		if !g.Skipped {
			word := strings.ToLower(g.Name)
			if g.Sets > 0 {
				word += " " + strconv.Itoa(g.Sets)
			} else {
				word += " (подходы не названы)"
			}
			out = append(out, word)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "подходы: " + strings.Join(out, ", ")
}

func (a *App) dayFood(ctx context.Context, date string) string {
	o, err := a.Tasks.Nutrition(ctx, date, date)
	if err != nil || len(o.Days) == 0 {
		return ""
	}
	day := o.Days[len(o.Days)-1]
	parts := []string{}
	for _, n := range []struct{ key, name, unit string }{{"kcal", "", "ккал"}, {"protein", "белок ", "г"}} {
		eaten, share := day.Total[n.key], ""
		v := strconv.Itoa(int(math.Round(eaten)))
		if goal := o.Targets.Values[n.key]; goal > 0 {
			v += " из " + strconv.Itoa(int(math.Round(goal)))
			share = fmt.Sprintf(" (%.0f %%)", eaten/goal*100)
		}
		parts = append(parts, n.name+v+" "+n.unit+share)
	}
	return "За день " + strings.Join(parts, ", ") + "."
}
