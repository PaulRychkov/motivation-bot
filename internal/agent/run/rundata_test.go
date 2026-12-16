package run

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
)

func askInBackground(t *testing.T, svc *Service, req contracts.AgentRequest) {
	t.Helper()
	raw, _ := json.Marshal(req)
	if err := svc.HandleMessage(context.Background(), kafkax.TopicAgentRequests, nil, raw); err != nil {
		t.Fatal(err)
	}
	settle(t, svc)
}

func TestAFailedModelIsExplainedInRussianAndTheRawErrorIsKept(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core)
	askInBackground(t, svc, contracts.AgentRequest{CorrelationID: "c1", Kind: models.KindQuestion, Context: map[string]any{
		"chat_id": testChat, "reason": "stall_nudge", "stall_minutes": 150, "pending_titles": []string{"Диплом"},
	}})
	if len(core.runs) != 1 || core.runs[0].Title != "Работа стоит" || core.runs[0].Kind != models.KindQuestion {
		t.Fatalf("run %+v", core.runs)
	}
	var model, fallback models.AgentStep
	for _, step := range core.steps {
		switch step.Kind {
		case models.StepModel:
			model = step
		case models.StepLog:
			fallback = step
		}
	}
	if model.Title != "Пишу сообщение" || model.Error != "Модель не ответила вовремя" || model.RawError != "context deadline exceeded" {
		t.Errorf("the model step: %+v", model)
	}
	if fallback.Title != "Модель не ответила, ушёл запасной текст" || fallback.Error != model.Error || fallback.RawError != model.RawError {
		t.Errorf("the fallback step: %+v", fallback)
	}
}

func TestADayReportRunCarriesTheReportAndTheVerdicts(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core)
	askInBackground(t, svc, contracts.AgentRequest{CorrelationID: "iv-1", Kind: models.KindDayReport, Context: map[string]any{
		"chat_id": testChat, "text": "Итог дня, чт 10.12",
		"day_report": map[string]any{"date": "2026-12-10", "review": map[string]any{
			"headline": "Подъём в 10:13", "good": []string{"Фокус 1 ч 20 мин", "Тренировка 40 мин"}, "bad": []string{"Отвлечения 2 ч"}, "tomorrow": "лечь до 22:00",
		}},
	}})
	if len(core.runs) != 1 || core.runs[0].Thread != models.ThreadPlan || core.runs[0].Title != "Отчёт о дне" {
		t.Fatalf("run %+v", core.runs)
	}
	if len(core.ends) != 1 || core.ends[0].Status != models.RunDone || core.ends[0].Result != "Итог дня, чт 10.12" {
		t.Fatalf("end %+v", core.ends)
	}
	var data struct {
		Report   map[string]any `json:"day_report"`
		Good     string         `json:"good"`
		Bad      string         `json:"bad"`
		Tomorrow string         `json:"tomorrow"`
		Headline string         `json:"headline"`
	}
	if err := json.Unmarshal(core.ends[0].Data, &data); err != nil {
		t.Fatalf("%v: %s", err, core.ends[0].Data)
	}
	if data.Report["date"] != "2026-12-10" || data.Good != "Фокус 1 ч 20 мин\nТренировка 40 мин" || data.Bad != "Отвлечения 2 ч" || data.Tomorrow != "лечь до 22:00" || data.Headline != "Подъём в 10:13" {
		t.Errorf("data %+v", data)
	}
	if len(core.steps) != 0 {
		t.Errorf("the report is computed, no model is asked: %+v", core.steps)
	}
}

func TestAWriteIsNotedInTheBodyThread(t *testing.T) {
	core := &fakeCore{}
	svc, _, _ := stand(t, core)
	args := `{"weight": 80}`
	svc.recordWrite(testChat, react.Step{Kind: react.StepTool, Name: "set_profile", Input: args, Output: "сохранено"})
	svc.recordWrite(testChat, react.Step{Kind: react.StepTool, Name: "get_profile", Input: "{}", Output: "{}"})
	settle(t, svc)
	if len(core.runs) != 1 || core.runs[0].Thread != models.ThreadBody || core.runs[0].Title != worklog.Done("set_profile", args) || core.runs[0].Title == "" {
		t.Fatalf("runs %+v", core.runs)
	}
	if len(core.steps) != 1 || core.steps[0].Kind != models.StepTool || len(core.ends) != 1 || core.ends[0].Status != models.RunDone {
		t.Errorf("steps %+v ends %+v", core.steps, core.ends)
	}
	if core.steps[0].ID == uuid.Nil {
		t.Error("a step without its own id")
	}
}
