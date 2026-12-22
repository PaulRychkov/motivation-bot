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
)

const platePhotoReply = `{"scene":{"kind":"food","text":"тарелка"},"photos":[{"i":1,"role":"overview","view":"top","meal":1}],"items":[
{"id":"a","name_ru":"куриная грудка жареная","group":"poultry","state":"fried","photo":1,"grams":{"low":110,"likely":150,"high":190},"visible_fat":"glossy"},
{"id":"b","name_ru":"рис отварной","group":"refined_grains","state":"boiled","photo":1,"grams":{"low":120,"likely":180,"high":240}}]}`

func TestAPhotoMealReachesTheFormWithoutTheModelRewritingIt(t *testing.T) {
	core := &fakeCore{}
	svc, llm, _ := stand(t, core,
		openrouter.Message{Content: platePhotoReply},
		toolCall("log_meal", `{"photo":1}`),
		openrouter.Message{Content: "Записал обед."})
	svc.TasksBase = fakeTasks(t)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 5, Text: "обед " + uuid.NewString(), Attachments: []string{"att1"}})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
	if len(llm.asked) < 3 {
		t.Fatalf("%d model calls", len(llm.asked))
	}
	vision := llm.asked[0]
	if len(vision.Messages) < 2 || len(vision.Messages[1].Images) != 1 {
		t.Fatalf("the first call is not the photo: %+v", vision.Messages)
	}
	dialog := llm.asked[1]
	var seen string
	for _, m := range dialog.Messages {
		seen += m.Content + "\n"
	}
	for _, want := range []string{"Блок 1", "куриная грудка жареная: 150 г (", "рис отварной: 180 г (", "log_meal с photo=1"} {
		if !strings.Contains(seen, want) {
			t.Errorf("the dialog does not see %q", want)
		}
	}
	if strings.Contains(seen, "guess_low") {
		t.Error("the dialog sees the numbers of the block as JSON")
	}
	if len(core.forms) != 1 || core.forms[0].Meal == nil {
		t.Fatalf("forms %+v", core.forms)
	}
	items := core.forms[0].Meal.Items
	if len(items) != 2 || items[0].Name != "куриная грудка жареная" || items[0].Guess != 150 || items[0].GuessLow <= 0 || items[0].GuessLow >= 150 || items[0].GuessHigh <= 150 {
		t.Fatalf("items %+v", items)
	}
	if len(items[0].Flags) != 1 || items[0].Flags[0] != "на масле" || items[1].Name != "рис отварной" || items[1].Guess != 180 {
		t.Errorf("items %+v", items)
	}
}

func TestThePhotoStepHasItsLineInTheWorkLog(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core,
		openrouter.Message{Content: platePhotoReply},
		toolCall("log_meal", `{"photo":1}`),
		openrouter.Message{Content: "ГОТОВО"})
	svc.TasksBase = fakeTasks(t)
	raw, _ := json.Marshal(contracts.TgUpdate{ChatID: testChat, MessageID: 6, Text: "ужин " + uuid.NewString(), Attachments: []string{"att2"}})
	if err := svc.handleUpdate(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
	core.mu.Lock()
	defer core.mu.Unlock()
	for _, step := range core.steps {
		if step.Title == worklog.PurposePhoto {
			return
		}
	}
	t.Fatalf("no step titled %q among %d steps", worklog.PurposePhoto, len(core.steps))
}
