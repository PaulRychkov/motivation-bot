package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/sqlitemigrate"
	migrationssqlite "github.com/PaulRychkov/motivation-bot/migrations_sqlite"
)

func buildSnapshot(args []string) error {
	flags := flag.NewFlagSet("snapshot", flag.ExitOnError)
	pg := flags.String("pg", "", "directory with the exported bot database")
	tasks := flags.String("tasks", "", "copy of tasks.db")
	pomodoro := flags.String("pomodoro", "", "copy of pomodoro.db")
	cutoff := flags.String("cutoff", "", "moment of the snapshot, "+momentLayout+" in "+zoneName)
	out := flags.String("out", "", "directory of the snapshot")
	if err := flags.Parse(args); err != nil {
		return err
	}
	at, err := parseMoment(*cutoff)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o700); err != nil {
		return err
	}
	core, tasksOut, pomodoroOut := filepath.Join(*out, "bot.db"), filepath.Join(*out, "tasks.db"), filepath.Join(*out, "pomodoro.db")
	for _, path := range []string{core, tasksOut, pomodoroOut} {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	rows, err := importBot(*pg, core)
	if err != nil {
		return err
	}
	if err := copyFile(*tasks, tasksOut); err != nil {
		return err
	}
	if err := copyFile(*pomodoro, pomodoroOut); err != nil {
		return err
	}
	if err := trimWorld(core, tasksOut, pomodoroOut, at); err != nil {
		return err
	}
	chatID, err := settle(core)
	if err != nil {
		return err
	}
	for _, path := range []string{tasksOut, pomodoroOut} {
		if _, err := settle(path); err != nil {
			return err
		}
	}
	meta := Meta{Cutoff: at.Format(momentLayout), Zone: zoneName, ChatID: chatID, BuiltAt: time.Now().In(zone()).Format(momentLayout), Rows: rows}
	if err := writeJSON(filepath.Join(*out, "meta.json"), meta); err != nil {
		return err
	}
	fmt.Printf("снимок на %s готов: %s\n", meta.Cutoff, *out)
	return nil
}

func settle(path string) (int64, error) {
	db, err := openSQLite(path)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var chatID int64
	columns, err := tableColumns(db, "chat_profiles")
	if err != nil {
		return 0, err
	}
	if len(columns) > 0 {
		if err := db.QueryRow(`SELECT chat_id FROM chat_profiles LIMIT 1`).Scan(&chatID); err != nil {
			return 0, fmt.Errorf("профиль в снимке: %w", err)
		}
	}
	for _, statement := range []string{`PRAGMA journal_mode=DELETE`, `VACUUM`} {
		if _, err := db.Exec(statement); err != nil {
			return 0, fmt.Errorf("%s %s: %w", path, statement, err)
		}
	}
	return chatID, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func exportedTypes(dir string) (map[string]map[string]string, []string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "columns"))
	if err != nil {
		return nil, nil, err
	}
	types := map[string]map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		parts := strings.Fields(line)
		if len(parts) != 3 {
			continue
		}
		if types[parts[0]] == nil {
			types[parts[0]] = map[string]string{}
		}
		types[parts[0]][parts[1]] = parts[2]
	}
	list, err := os.ReadFile(filepath.Join(dir, "tables"))
	if err != nil {
		return nil, nil, err
	}
	return types, strings.Fields(string(list)), nil
}

func importBot(dir, path string) (map[string]int, error) {
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := sqlitemigrate.Up(db, migrationssqlite.FS); err != nil {
		return nil, err
	}
	for _, statement := range []string{`PRAGMA foreign_keys=OFF`, `PRAGMA ignore_check_constraints=ON`} {
		if _, err := db.Exec(statement); err != nil {
			return nil, err
		}
	}
	types, tables, err := exportedTypes(dir)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, table := range tables {
		columns, err := tableColumns(db, table)
		if err != nil {
			return nil, err
		}
		file, err := os.Open(filepath.Join(dir, table+".jsonl"))
		if err != nil {
			return nil, err
		}
		if len(columns) == 0 {
			info, _ := file.Stat()
			_ = file.Close()
			if info != nil && info.Size() > 0 {
				return nil, fmt.Errorf("таблицы %s нет в migrations_sqlite, а в базе бота она не пуста", table)
			}
			continue
		}
		known := map[string]bool{}
		for _, c := range columns {
			known[c.name] = true
		}
		tx, err := db.Begin()
		if err != nil {
			_ = file.Close()
			return nil, err
		}
		reader := bufio.NewReader(file)
		for {
			line, readErr := reader.ReadString('\n')
			if line = strings.TrimSpace(line); line != "" {
				var fields map[string]json.RawMessage
				if err := json.Unmarshal([]byte(line), &fields); err != nil {
					return nil, fmt.Errorf("%s: %w", table, err)
				}
				var names, marks []string
				var values []any
				for _, name := range sortedKeys(fields) {
					value, err := convert(types[table][name], fields[name])
					if err != nil {
						return nil, fmt.Errorf("%s.%s: %w", table, name, err)
					}
					if !known[name] {
						if value != nil {
							return nil, fmt.Errorf("колонки %s.%s нет в migrations_sqlite", table, name)
						}
						continue
					}
					names, marks, values = append(names, `"`+name+`"`), append(marks, "?"), append(values, value)
				}
				statement := `INSERT OR REPLACE INTO "` + table + `" (` + strings.Join(names, ",") + `) VALUES (` + strings.Join(marks, ",") + `)`
				if _, err := tx.Exec(statement, values...); err != nil {
					return nil, fmt.Errorf("%s: %w", table, err)
				}
				counts[table]++
			}
			if errors.Is(readErr, io.EOF) {
				break
			}
			if readErr != nil {
				return nil, fmt.Errorf("%s: %w", table, readErr)
			}
		}
		_ = file.Close()
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("%s: %w", table, err)
		}
		fmt.Printf("%-18s %d\n", table, counts[table])
	}
	return counts, nil
}

func convert(kind string, raw json.RawMessage) (any, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	switch kind {
	case "jsonb", "json":
		return string(raw), nil
	case "bool":
		var v bool
		return v, json.Unmarshal(raw, &v)
	case "int2", "int4", "int8":
		var v int64
		return v, json.Unmarshal(raw, &v)
	case "float4", "float8", "numeric":
		var v float64
		return v, json.Unmarshal(raw, &v)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil, err
	}
	switch kind {
	case "timestamptz", "timestamp":
		at, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return nil, err
		}
		return at.UTC(), nil
	case "bytea":
		return hex.DecodeString(strings.TrimPrefix(text, `\x`))
	}
	return text, nil
}
