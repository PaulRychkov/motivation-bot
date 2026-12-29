package transcript

import (
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestAReplyIsShownWithTheMessageItAnswers(t *testing.T) {
	asked := said(models.RoleAssistant, models.OriginBackground, "Начал собираться на «Зал»?", "2026-12-14 08:00")
	asked.ID = uuid.MustParse("aaaaaaaa-0000-4000-8000-000000000000")
	yes := said(models.RoleUser, models.OriginDialog, "да", "2026-12-14 08:05")
	yes.ReplyToID = &asked.ID
	lost := said(models.RoleUser, models.OriginDialog, "и это тоже", "2026-12-14 08:06")
	gone := uuid.MustParse("bbbbbbbb-0000-4000-8000-000000000000")
	lost.ReplyToID = &gone

	got := Conversation([]models.DialogMessage{asked, yes, lost}, nil, models.Order{}, zone)
	want := []string{
		"[14.12 08:05 #1a2b3c4d] да\n[это ответ на сообщение #aaaaaaaa: «Начал собираться на «Зал»?»]",
		"[14.12 08:06 #1a2b3c4d] и это тоже\n[это ответ на сообщение #bbbbbbbb]",
	}
	if len(got) < 2 || got[len(got)-2].Content != want[0] || got[len(got)-1].Content != want[1] {
		t.Errorf("%+v", got)
	}
}
