package run

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func TestWhatWasNotDoneIsNamedOnlyInWordsMeantForHim(t *testing.T) {
	u := &turn{attempt: &attempt{}}
	for missing, want := range map[string]string{
		"перестать игнорировать его сообщения": nothingReady,
		"назвать балл питания":                 "Не вышло: назвать балл питания.",
	} {
		if got := u.undone([]string{missing}); got != want {
			t.Errorf("%q: %q", missing, got)
		}
	}
	if got := u.undone([]string{"ответить ему по делу", "перенести зал"}); got != "Не вышло: перенести зал." {
		t.Errorf("mixed: %q", got)
	}
}

func TestAnEarlierPhotoIsSeenOnlyWhenHeMeansIt(t *testing.T) {
	now := time.Date(2026, 12, 29, 2, 2, 0, 0, time.UTC)
	photo := func(text string, at time.Time) models.ToolCall {
		return models.ToolCall{Tool: transcript.PhotoTool, Output: text, At: at}
	}
	before := []models.ToolCall{photo("старая банка", now.Add(-60*time.Hour)), photo("тунец 185 г", now.Add(-5*time.Hour))}
	a := &attempt{order: models.Order{CreatedAt: now}}
	if got := a.seenPhotos("пол банки тунца (те же что и с фото)", before); got != "тунец 185 г" {
		t.Errorf("the photo he means: %q", got)
	}
	if got := a.seenPhotos("пол банки тунца", before); got != "" {
		t.Errorf("he did not mention a photo: %q", got)
	}
	a.order.Calls = []models.ToolCall{photo("новая банка", now)}
	if got := a.seenPhotos("то, что на фото", before); got != "новая банка" {
		t.Errorf("the attached photo comes first: %q", got)
	}
}

func TestOnlyARefusalOfAReminderNeedsHisWords(t *testing.T) {
	for outcome, free := range map[string]bool{"rescheduled": true, "activated": true, "refused": false} {
		args, _ := json.Marshal(map[string]string{"intervention_id": "x", "outcome": outcome})
		if got := goesOn("set_intervention_outcome", args); got != free {
			t.Errorf("%s: %v", outcome, got)
		}
	}
	if goesOn("edit_meal", json.RawMessage(strings.Repeat(" ", 1)+`{}`)) {
		t.Error("another tool is always weighed")
	}
}
