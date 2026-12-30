package gate

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func asks(o *oracle) *Consent {
	return &Consent{Ask: o.ask, Model: "judge", Prompt: "реши", Dialog: "[17.12 00:40] Павел: Сколько весит упаковка", Said: "Сколько весит упаковка"}
}

func TestAnUnaskedChangeIsStoppedWithTheReason(t *testing.T) {
	o := &oracle{answers: []string{`{"allowed":false,"why":"он спрашивает вес упаковки."}`, `{"allowed":true}`}}
	c := asks(o)
	err := c.Refusal(context.Background(), "log_meal", "записал еду", json.RawMessage(`{"items":[{"name":"пирог"}]}`))
	if err == nil || !strings.Contains(err.Error(), "он спрашивает вес упаковки") || !strings.Contains(err.Error(), "данные прежние") {
		t.Fatalf("refusal %v", err)
	}
	asked := o.asked[0].Messages[1].Content
	for _, part := range []string{"Сколько весит упаковка", "log_meal", "пирог"} {
		if !strings.Contains(asked, part) {
			t.Errorf("%q is not shown: %s", part, asked)
		}
	}
	if err := c.Refusal(context.Background(), "log_body", "записал вес", nil); err != nil {
		t.Fatalf("one refusal does not forbid other changes: %v", err)
	}
}

func TestAFactAboutHisDayIsStoppedOnlyByABan(t *testing.T) {
	c := asks(&oracle{answers: []string{`{"allowed":false,"why":"время наугад"}`, `{"allowed":false,"all":true,"why":"он запретил записывать"}`}})
	if err := c.Refusal(context.Background(), "report_event", "записал время события", nil); err != nil {
		t.Fatalf("what he says about his day is recorded: %v", err)
	}
	if err := c.Refusal(context.Background(), "report_event", "записал время события", nil); err == nil {
		t.Fatal("the ban holds")
	}
}

func TestAFullBanStopsEveryNextChangeWithoutAsking(t *testing.T) {
	o := &oracle{answers: []string{`{"allowed":false,"all":true,"why":"он запретил любые действия"}`}}
	c := asks(o)
	for range 3 {
		if err := c.Refusal(context.Background(), "edit_meal", "исправил запись о еде", nil); err == nil {
			t.Fatal("the ban holds")
		}
	}
	if len(o.asked) != 1 {
		t.Fatalf("%d questions, want 1", len(o.asked))
	}
}

func TestASilentCheckDoesNotStopTheWork(t *testing.T) {
	if err := asks(&oracle{}).Refusal(context.Background(), "log_meal", "записал еду", nil); err != nil {
		t.Fatalf("no answer of the model is not a refusal: %v", err)
	}
	if err := asks(&oracle{answers: []string{"да", "да"}}).Refusal(context.Background(), "log_meal", "записал еду", nil); err != nil {
		t.Fatalf("an unreadable answer is not a refusal: %v", err)
	}
}
