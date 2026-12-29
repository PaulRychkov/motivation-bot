package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type cutter struct {
	db    *sql.DB
	at    string
	today string
	fail  error
}

func (c *cutter) has(table string) bool {
	if c.fail != nil {
		return false
	}
	columns, err := tableColumns(c.db, table)
	if err != nil {
		c.fail = err
		return false
	}
	return len(columns) > 0
}

func (c *cutter) run(table, statement string) {
	if !c.has(table) {
		return
	}
	var args []any
	for name, value := range map[string]string{"at": c.at, "today": c.today} {
		if strings.Contains(statement, ":"+name) {
			args = append(args, sql.Named(name, value))
		}
	}
	if _, err := c.db.Exec(statement, args...); err != nil {
		c.fail = fmt.Errorf("%s: %w", statement, err)
	}
}

func (c *cutter) later(table, column string) {
	c.run(table, fmt.Sprintf(`DELETE FROM %s WHERE julianday(%s) > julianday(:at)`, table, column))
}

func (c *cutter) arrived(table string) {
	c.later(table, "occurred_at")
	c.later(table, "created_at")
}

func cutFile(path string, at time.Time, trim func(*cutter)) error {
	db, err := openSQLite(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	if _, err := db.Exec(`PRAGMA ignore_check_constraints=ON`); err != nil {
		return err
	}
	c := &cutter{db: db, at: at.UTC().Format(time.RFC3339Nano), today: at.In(zone()).Format("2006-01-02")}
	trim(c)
	return c.fail
}

func trimBot(c *cutter) {
	c.run("dialog_messages", `UPDATE dialog_messages SET content = original_content, original_content = NULL, edited_at = NULL WHERE julianday(edited_at) > julianday(:at) AND original_content IS NOT NULL`)
	c.run("dialog_messages", `UPDATE dialog_messages SET deleted_at = NULL WHERE julianday(deleted_at) > julianday(:at)`)
	c.later("dialog_messages", "created_at")
	c.later("attachments", "created_at")
	c.run("agent_steps", `DELETE FROM agent_steps WHERE julianday(started_at) > julianday(:at) OR run_id IN (SELECT id FROM agent_runs WHERE julianday(started_at) > julianday(:at))`)
	c.later("agent_runs", "started_at")
	c.later("dialog_orders", "created_at")
	c.run("dialog_orders", `UPDATE dialog_orders SET status = 'dropped', next_at = NULL WHERE status = 'open'`)
	c.later("forms", "created_at")
	c.later("interventions", "sent_at")
	c.run("interventions", `UPDATE interventions SET outcome = 'pending', evidence = '[]', outcome_at = NULL WHERE julianday(outcome_at) > julianday(:at)`)
	c.arrived("inbox_events")
	c.arrived("device_events")
	c.later("meal_estimates", "recorded_at")
	c.later("event_runs", "created_at")
	c.run("event_runs", `UPDATE event_runs SET ended_at = NULL WHERE julianday(ended_at) > julianday(:at)`)
	c.later("bot_questions", "asked_at")
	c.run("bot_questions", `UPDATE bot_questions SET answer = NULL, answered_at = NULL WHERE julianday(answered_at) > julianday(:at)`)
	c.later("nudge_claims", "created_at")
	c.later("day_starts", "starts_at")
	c.later("agent_notes", "created_at")
	c.run("agent_notes", `DELETE FROM agent_notes WHERE key LIKE '%:%' AND julianday(updated_at) > julianday(:at)`)
	c.later("brand_foods", "found_at")
	c.run("day_plans", `DELETE FROM day_plans WHERE date > :today`)
	c.run("events_outbox", `DELETE FROM events_outbox`)
}

func trimTasks(c *cutter) {
	c.run("records", `DELETE FROM records WHERE julianday(at) > julianday(:at)`)
	c.run("records", `DELETE FROM records WHERE (at IS NULL OR at = '') AND date IS NOT NULL AND date > :today`)
	c.run("records", `DELETE FROM records WHERE julianday(created_at) > julianday(:at)`)
	c.run("task_occurrences", `UPDATE task_occurrences SET status = 'pending', completed_at = NULL WHERE julianday(completed_at) > julianday(:at)`)
	c.later("tasks", "created_at")
	c.later("topics", "created_at")
	c.run("events_outbox", `DELETE FROM events_outbox`)
}

func trimPomodoro(c *cutter) {
	c.later("sessions", "started_at")
	c.run("sessions", `UPDATE sessions SET
		paused_total_seconds = 0,
		paused_at = COALESCE((SELECT started_at FROM activity_segments a WHERE a.session_id = sessions.id AND a.kind = 'idle' AND julianday(a.started_at) <= julianday(:at) AND julianday(a.ended_at) > julianday(:at) ORDER BY julianday(a.started_at) DESC LIMIT 1),
			(SELECT MIN(b.started_at) FROM sessions b WHERE b.device = sessions.device AND julianday(b.started_at) > julianday(sessions.started_at) AND (b.ended_at IS NULL OR julianday(b.ended_at) > julianday(:at))),
			paused_at),
		ended_at = NULL, outcome = NULL, focus_seconds = NULL, credit_twelfths = NULL
		WHERE julianday(ended_at) > julianday(:at) OR julianday(paused_at) > julianday(:at)`)
	c.run("sessions", `UPDATE sessions SET paused_at = NULL WHERE julianday(paused_at) > julianday(:at)`)
	c.later("activity_segments", "started_at")
	c.run("activity_segments", `UPDATE activity_segments SET ended_at = strftime('%Y-%m-%dT%H:%M:%f', :at) || '000000Z' WHERE julianday(ended_at) > julianday(:at)`)
	c.later("browser_visits", "visited_at")
	c.later("day_starts", "starts_at")
	c.run("plan_slots", `DELETE FROM plan_slots WHERE date > :today`)
	c.run("events_outbox", `DELETE FROM events_outbox`)
}

func trimWorld(core, tasks, pomodoro string, at time.Time) error {
	if err := cutFile(core, at, trimBot); err != nil {
		return fmt.Errorf("бот: %w", err)
	}
	if err := cutFile(tasks, at, trimTasks); err != nil {
		return fmt.Errorf("задачи: %w", err)
	}
	if err := cutFile(pomodoro, at, trimPomodoro); err != nil {
		return fmt.Errorf("помидор: %w", err)
	}
	return nil
}
