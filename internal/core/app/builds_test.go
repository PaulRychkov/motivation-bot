package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type statements struct {
	gormlogger.Interface
	mu   *sync.Mutex
	seen *[]string
}

func (s statements) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, _ := fc()
	s.mu.Lock()
	defer s.mu.Unlock()
	*s.seen = append(*s.seen, sql)
}

func (s statements) LogMode(gormlogger.LogLevel) gormlogger.Interface { return s }

func TestRetentionKeepsTheDialogAndTwoLatestBuildsOfEveryApp(t *testing.T) {
	a := sqliteApp(t, "")
	ctx := context.Background()
	p, err := a.ProfileByChatID(ctx, testChatID)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().AddDate(0, -3, 0)
	attach := func(mime string, created time.Time) uuid.UUID {
		file, err := a.SaveAttachment(ctx, models.Attachment{ChatID: testChatID, Mime: mime, Body: []byte("PK")})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.DB.Model(&models.Attachment{}).Where("id = ?", file.ID).Update("created_at", created).Error; err != nil {
			t.Fatal(err)
		}
		return file.ID
	}
	ids := map[string]uuid.UUID{}
	for i, name := range []string{"tasks-1.0.9", "tasks-1.0.10", "tasks-1.0.11", "phone-focus-1.0.20", "phone-focus-1.0.3", "chat-1.0.2"} {
		ids[name] = attach(apkMime, old.Add(time.Duration(i)*time.Hour))
		text := fmt.Sprintf("Сборка %s\n\nhttps://example.test/chat/files/%s/%s.apk?key=k", name, ids[name], name)
		msg := models.DialogMessage{ChatProfileID: p.ID, Role: models.RoleAssistant, Content: &text, Origin: models.OriginBackground, CreatedAt: old}
		if err := a.DB.Create(&msg).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids["orphan"] = attach(apkMime, old)
	ids["fresh orphan"] = attach(apkMime, time.Now().UTC())
	ids["photo"] = attach("image/jpeg", old)

	var mu sync.Mutex
	var seen []string
	plain := a.DB
	a.DB = a.DB.Session(&gorm.Session{Logger: statements{Interface: gormlogger.Default, mu: &mu, seen: &seen}})
	a.retentionTick(ctx)
	a.DB = plain

	for _, sql := range seen {
		if strings.Contains(sql, "DELETE") && strings.Contains(sql, "dialog_messages") {
			t.Errorf("the dialog is deleted by age: %s", sql)
		}
	}
	kept := map[string]bool{"tasks-1.0.10": true, "tasks-1.0.11": true, "phone-focus-1.0.20": true, "phone-focus-1.0.3": true,
		"chat-1.0.2": true, "fresh orphan": true, "photo": true, "tasks-1.0.9": false, "orphan": false}
	for name, want := range kept {
		var n int64
		a.DB.Model(&models.Attachment{}).Where("id = ?", ids[name]).Count(&n)
		if (n == 1) != want {
			t.Errorf("%s: kept %v, want %v", name, n == 1, want)
		}
	}
}
