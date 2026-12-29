package run

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const plate = "Еда: тарелка плова.\n- плов с курицей, 1 порция, около 300 г (250–350)"

func showPhoto(t *testing.T, svc *Service, text string, photos ...string) {
	t.Helper()
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: text, Attachments: photos})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
}

func TestANewPhotoIsLookedAtBeforeTheModelAnswers(t *testing.T) {
	core, photo := &fakeCore{}, uuid.NewString()
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "На тарелке плов, около 300 г."})
	llm.seen = plate
	showPhoto(t, svc, "что это?", photo)
	if len(llm.looks) != 1 || len(llm.looks[0].Messages[1].Images) != 1 || !strings.Contains(llm.looks[0].Messages[1].Content, "что это?") {
		t.Fatalf("looks %+v", llm.looks)
	}
	if got := lastOf(llm.asked[0]); got.Role != "tool" || got.Content != plate {
		t.Errorf("the model does not see what is on the photo: %+v", got)
	}
	if calls := core.orders[0].Calls; len(calls) != 1 || calls[0].Tool != "look_at_photo" || !strings.Contains(calls[0].Input, photo[:8]) || len(core.sent) != 1 {
		t.Errorf("calls %+v, sent %+v", calls, core.sent)
	}
	for _, step := range core.steps {
		if step.Title == worklog.PurposePhoto {
			return
		}
	}
	t.Errorf("no step titled %q", worklog.PurposePhoto)
}

func TestAnOldPhotoCanBeLookedAtAgain(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, toolCall("look_at_photo", `{"photo":"2d4faf13","question":"сколько штук"}`), openrouter.Message{Content: "Три штуки."})
	llm.seen = plate
	photo := uuid.MustParse("2d4faf13-0000-4000-8000-000000000000")
	old := message(models.RoleUser, models.OriginDialog, "обед", svc.now().Add(-1))
	raw, _ := json.Marshal([]uuid.UUID{photo})
	old.Attachments = raw
	core.history = []models.DialogMessage{old}
	tell(t, svc, "сколько их там было?")
	settle(t, svc)
	if len(llm.looks) != 1 || !strings.Contains(llm.looks[0].Messages[1].Content, "сколько штук") || len(core.sent) != 1 {
		t.Fatalf("looks %+v, sent %+v", llm.looks, core.sent)
	}
	if got := lastOf(llm.asked[1]); got.Content != plate {
		t.Errorf("what the model reads: %+v", got)
	}
}

func TestAPhotoThatCannotBeReadIsNamed(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{}, openrouter.Message{Content: "Фото не открылось."})
	showPhoto(t, svc, "что это?", uuid.NewString())
	if got := lastOf(llm.asked[0]); !strings.Contains(got.Content, "Фото разобрать не получилось") {
		t.Errorf("the model is not told: %+v", got)
	}
}

func TestTheSearchAnswersWithWhatWasFound(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, toolCall("web_search", `{"query":"калорийность донат Бургер Кинг Казахстан"}`), openrouter.Message{Content: "257 ккал в штуке."})
	llm.found = "- донат 57 г, 257 ккал в штуке — https://burgerking.kz/donut"
	tell(t, svc, "сколько калорий в донате из бургер кинга?")
	settle(t, svc)
	if len(llm.searches) != 1 || len(llm.searches[0].Tools) != 1 || !strings.Contains(llm.searches[0].Messages[1].Content, "донат Бургер Кинг") || !strings.Contains(llm.searches[0].Messages[1].Content, "2026-12-14") {
		t.Fatalf("searches %+v", llm.searches)
	}
	if got := lastOf(llm.asked[1]); got.Content != llm.found || len(core.sent) != 1 {
		t.Errorf("read %+v, sent %+v", got, core.sent)
	}
}

func TestSeveralNewPhotosAreSeenInOneLook(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core, openrouter.Message{Content: "Одна пачка с двух сторон."})
	llm.seen = plate
	first, second := uuid.NewString(), uuid.NewString()
	showPhoto(t, svc, "вот пачка", first, second)
	if len(llm.looks) != 1 || len(llm.looks[0].Messages[1].Images) != 2 {
		t.Fatalf("looks %+v", llm.looks)
	}
	calls := core.orders[0].Calls
	if len(calls) != 2 || calls[0].Output != plate || !strings.Contains(calls[1].Input, second[:8]) || !strings.Contains(calls[1].Output, first[:8]) {
		t.Errorf("calls %+v", calls)
	}
}

func TestTheCaptionIsGivenAsACaptionNotAsAQuestion(t *testing.T) {
	svc, llm, _ := stand(t, &fakeCore{}, openrouter.Message{Content: "На фото плов."})
	llm.seen = plate
	showPhoto(t, svc, "обед на завтра", uuid.NewString())
	got := llm.looks[0].Messages[1].Content
	if !strings.Contains(got, "Подпись Павла к нему: обед на завтра") || strings.Contains(got, "Особенно важно") {
		t.Errorf("the request: %q", got)
	}
}
