package run

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func TestTheSameWordsAreAnsweredTheSameWayInTheAppAndInTelegram(t *testing.T) {
	const said = "бицепс 6 подходов и что делать завтра?"
	type outcome struct {
		asked []openrouter.ChatRequest
		sent  []string
		forms []models.FormOpening
		gates []string
	}
	through := func(upd contracts.TgUpdate) outcome {
		core := &fakeCore{}
		svc, llm, _ := stand(t, core,
			toolCall("log_workout", `{"groups":[{"name":"Бицепс","sets":6}]}`),
			openrouter.Message{Content: "Записал бицепс, 6 подходов. Завтра грудь."})
		svc.TasksBase = fakeTasks(t)
		upd.ChatID, upd.Text = testChat, said
		raw, _ := json.Marshal(upd)
		if err := svc.HandleMessage(context.Background(), kafkax.TopicTgUpdates, nil, raw); err != nil {
			t.Fatal(err)
		}
		settle(t, svc)
		out := outcome{asked: llm.asked, gates: llm.checks, forms: slices.Clone(core.forms)}
		for _, m := range core.sent {
			out.sent = append(out.sent, m.Text)
		}
		for i := range out.forms {
			out.forms[i].RunID = nil
		}
		return out
	}
	app := through(contracts.TgUpdate{Channel: contracts.ChannelApp, DialogID: uuid.NewString()})
	telegram := through(contracts.TgUpdate{MessageID: 5})
	if len(app.asked) != 2 || len(app.forms) != 1 || len(app.sent) != 1 || len(app.gates) == 0 {
		t.Fatalf("the app was not served: %d model calls, forms %+v, sent %q, checks %q", len(app.asked), app.forms, app.sent, app.gates)
	}
	appAsked, _ := json.Marshal(app.asked)
	telegramAsked, _ := json.Marshal(telegram.asked)
	if string(appAsked) != string(telegramAsked) {
		t.Errorf("the model is asked differently:\napp      %s\ntelegram %s", appAsked, telegramAsked)
	}
	if !reflect.DeepEqual(app.sent, telegram.sent) || !reflect.DeepEqual(app.forms, telegram.forms) || !slices.Equal(app.gates, telegram.gates) {
		t.Errorf("app %+v %q %q, telegram %+v %q %q", app.forms, app.sent, app.gates, telegram.forms, telegram.sent, telegram.gates)
	}
}
