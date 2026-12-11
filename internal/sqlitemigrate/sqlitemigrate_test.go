package sqlitemigrate

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	migrationssqlite "github.com/PaulRychkov/motivation-bot/migrations_sqlite"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	path := "file:" + strings.ReplaceAll(filepath.Join(t.TempDir(), "bot.db"), "\\", "/") + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := gorm.Open(gormlite.Open(path), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func TestUpgradeKeepsDataAndAddsDayReport(t *testing.T) {
	db := openTestDB(t)
	body, err := migrationssqlite.FS.ReadFile("000001_init.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range splitStatements(string(body)) {
		mustExec(t, db, stmt)
	}
	mustExec(t, db, `CREATE TABLE schema_migrations (version integer PRIMARY KEY, applied_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	mustExec(t, db, `INSERT INTO schema_migrations (version) VALUES (1)`)
	mustExec(t, db, `INSERT INTO chat_profiles (id, chat_id, timezone) VALUES ('p1', 42, 'Asia/Qyzylorda')`)
	mustExec(t, db, `INSERT INTO interventions (id, chat_profile_id, kind, triggered_by, body, tone, sent_at, window_ends_at, local_date)
		VALUES ('iv1', 'p1', 'evening_review', 'schedule', 'итог', 'neutral', '2026-12-09T15:00:00Z', '2026-12-09T19:00:00Z', '2026-12-09')`)
	mustExec(t, db, `INSERT INTO dialog_messages (id, chat_profile_id, role, content, intervention_id) VALUES ('m1', 'p1', 'assistant', 'итог', 'iv1')`)

	if err := Up(db, migrationssqlite.FS); err != nil {
		t.Fatal(err)
	}
	if err := Up(db, migrationssqlite.FS); err != nil {
		t.Fatalf("повторный запуск: %v", err)
	}

	var link sql.NullString
	if err := db.QueryRow(`SELECT intervention_id FROM dialog_messages WHERE id = 'm1'`).Scan(&link); err != nil || link.String != "iv1" {
		t.Fatalf("связь диалога с интервенцией потеряна: %v %v", link, err)
	}
	var kept int
	if err := db.QueryRow(`SELECT count(*) FROM interventions WHERE id = 'iv1' AND body = 'итог'`).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("интервенция не перенесена: %d %v", kept, err)
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Error("нарушены внешние ключи после пересборки")
	}
	_ = rows.Close()

	mustExec(t, db, `UPDATE chat_profiles SET day_report_min = 1320 WHERE id = 'p1'`)
	if _, err := db.Exec(`UPDATE chat_profiles SET day_report_min = 1440 WHERE id = 'p1'`); err == nil {
		t.Error("day_report_min вне суток должен отклоняться")
	}
	insertReport := `INSERT INTO interventions (id, chat_profile_id, kind, triggered_by, body, tone, sent_at, window_ends_at, local_date, stage, snooze_until)
		VALUES (?, 'p1', 'day_report', 'schedule', 'отчёт', 'neutral', '2026-12-10T17:00:00Z', '2026-12-10T19:00:00Z', '2026-12-10', NULL, NULL)`
	mustExec(t, db, insertReport, "iv2")
	if _, err := db.Exec(insertReport, "iv3"); err == nil {
		t.Error("второй day_report за тот же день должен упираться в уникальный индекс")
	}
	mustExec(t, db, `DELETE FROM interventions WHERE id = 'iv1'`)
	if err := db.QueryRow(`SELECT intervention_id FROM dialog_messages WHERE id = 'm1'`).Scan(&link); err != nil || link.Valid {
		t.Errorf("ON DELETE SET NULL должен работать на новой таблице: %v %v", link, err)
	}

	insertEvent := `INSERT INTO device_events (id, chat_id, device_id, source, kind, package, title, occurred_at)
		VALUES (?, 42, 'phone-1', 'phone', 'app_resumed', 'com.google.android.youtube', '', '2026-12-10T01:00:00Z') ON CONFLICT DO NOTHING`
	first, err := db.Exec(insertEvent, "e1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.Exec(insertEvent, "e2")
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := first.RowsAffected(); n != 1 {
		t.Errorf("первая вставка события: %d", n)
	}
	if n, _ := second.RowsAffected(); n != 0 {
		t.Errorf("повтор события должен игнорироваться: %d", n)
	}
	ups, err := fs.Glob(migrationssqlite.FS, "*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	var versions int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&versions); err != nil || versions != len(ups) {
		t.Errorf("применённых миграций: %d из %d %v", versions, len(ups), err)
	}
}
