package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	_ "github.com/ncruces/go-sqlite3/driver"
)

func openSQLite(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", "file:"+strings.ReplaceAll(path, "\\", "/")+"?_txlock=immediate&_pragma=busy_timeout(10000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

type column struct {
	name string
	pk   int
}

func tableColumns(db *sql.DB, table string) ([]column, error) {
	rows, err := db.Query(`SELECT name, pk FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.pk); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

type tableSpec struct {
	file    string
	table   string
	compare []string
}

var watched = []tableSpec{
	{file: "tasks", table: "records"},
	{file: "tasks", table: "tasks"},
	{file: "tasks", table: "task_occurrences"},
	{file: "tasks", table: "topics"},
	{file: "tasks", table: "day_plans"},
	{file: "tasks", table: "day_plan_items"},
	{file: "bot", table: "chat_profiles"},
	{file: "bot", table: "agent_notes"},
	{file: "bot", table: "meal_estimates"},
	{file: "bot", table: "forms"},
	{file: "bot", table: "event_runs"},
	{file: "bot", table: "bot_questions"},
	{file: "bot", table: "interventions"},
	{file: "bot", table: "nudge_claims"},
	{file: "bot", table: "day_plans"},
	{file: "bot", table: "day_starts"},
	{file: "bot", table: "brand_foods"},
	{file: "pomodoro", table: "sessions"},
	{file: "pomodoro", table: "settings"},
	{file: "pomodoro", table: "presets"},
	{file: "pomodoro", table: "preset_schedule"},
	{file: "pomodoro", table: "plan_slots", compare: []string{"date", "idx", "task_title", "label", "pinned", "pinned_focus", "pinned_break"}},
}

type row map[string]any

type State map[string]map[string]row

type Change struct {
	Key    string         `json:"key"`
	Row    map[string]any `json:"row,omitempty"`
	Before map[string]any `json:"before,omitempty"`
	After  map[string]any `json:"after,omitempty"`
}

type TableDiff struct {
	Added   []Change `json:"added,omitempty"`
	Changed []Change `json:"changed,omitempty"`
	Removed []Change `json:"removed,omitempty"`
}

func readState(paths map[string]string) (State, error) {
	state := State{}
	open := map[string]*sql.DB{}
	defer func() {
		for _, db := range open {
			_ = db.Close()
		}
	}()
	for _, spec := range watched {
		db := open[spec.file]
		if db == nil {
			var err error
			if db, err = openSQLite(paths[spec.file]); err != nil {
				return nil, err
			}
			open[spec.file] = db
		}
		columns, err := tableColumns(db, spec.table)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", spec.file, spec.table, err)
		}
		if len(columns) == 0 {
			continue
		}
		if len(spec.compare) > 0 {
			columns = slices.DeleteFunc(columns, func(c column) bool { return !slices.Contains(spec.compare, c.name) })
		}
		columns = slices.DeleteFunc(columns, func(c column) bool { return c.name == "updated_at" })
		rows, err := readRows(db, spec.table, columns)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", spec.file, spec.table, err)
		}
		state[spec.file+"."+spec.table] = rows
	}
	return state, nil
}

func readRows(db *sql.DB, table string, columns []column) (map[string]row, error) {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = `"` + c.name + `"`
	}
	result, err := db.Query(`SELECT ` + strings.Join(names, ",") + ` FROM "` + table + `"`)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	out := map[string]row{}
	for result.Next() {
		values := make([]any, len(columns))
		into := make([]any, len(columns))
		for i := range values {
			into[i] = &values[i]
		}
		if err := result.Scan(into...); err != nil {
			return nil, err
		}
		r := row{}
		var key, whole []string
		for i, c := range columns {
			r[c.name] = plain(values[i])
			text := fmt.Sprint(r[c.name])
			whole = append(whole, text)
			if c.pk > 0 {
				key = append(key, text)
			}
		}
		if len(key) == 0 {
			key = whole
		}
		out[strings.Join(key, "|")] = r
	}
	return out, result.Err()
}

func plain(value any) any {
	switch v := value.(type) {
	case []byte:
		if utf8.Valid(v) {
			return plain(string(v))
		}
		return fmt.Sprintf("<%d байт>", len(v))
	case string:
		if trimmed := strings.TrimSpace(v); (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
			return json.RawMessage(trimmed)
		}
		return v
	}
	return value
}

func sameValue(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

var naming = []string{"id", "title", "name", "key", "kind", "date", "task_title", "label", "status", "idx"}

func diffState(before, after State) map[string]TableDiff {
	out := map[string]TableDiff{}
	for table, now := range after {
		was := before[table]
		var diff TableDiff
		for _, key := range sortedKeys(now) {
			r := now[key]
			old, existed := was[key]
			if !existed {
				diff.Added = append(diff.Added, Change{Key: key, Row: r})
				continue
			}
			change := Change{Key: key, Row: map[string]any{}, Before: map[string]any{}, After: map[string]any{}}
			for name, value := range r {
				if !sameValue(value, old[name]) {
					change.Before[name], change.After[name] = old[name], value
				}
			}
			if len(change.After) == 0 {
				continue
			}
			for _, name := range naming {
				if value, has := r[name]; has && value != nil {
					change.Row[name] = value
				}
			}
			diff.Changed = append(diff.Changed, change)
		}
		for _, key := range sortedKeys(was) {
			if _, stays := now[key]; !stays {
				diff.Removed = append(diff.Removed, Change{Key: key, Row: was[key]})
			}
		}
		if len(diff.Added)+len(diff.Changed)+len(diff.Removed) > 0 {
			out[table] = diff
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
