package run

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/worklog"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

func withHelper(svc *Service) {
	svc.Cfg.LLMHelperModel, svc.Cfg.HelperMaxSteps, svc.Cfg.HelperTimeoutSec, svc.Cfg.HelperCalls = "small", 4, 30, 3
}

func toolNames(in openrouter.ChatRequest) []string {
	var out []string
	for _, d := range in.Tools {
		out = append(out, d.Function.Name)
	}
	return out
}

func lastOf(in openrouter.ChatRequest) openrouter.Message { return in.Messages[len(in.Messages)-1] }

func gym() *fakeCore {
	return &fakeCore{journal: models.Journal{Entries: []models.JournalEntry{{}}, Text: "- 09:45–10:21 (36 мин) Тренировка [по браслету]\n"}}
}

func TestTheMainModelHandsAReadingTaskToTheHelper(t *testing.T) {
	core := gym()
	svc, llm, _ := stand(t, core,
		toolCall("delegate", `{"task":"когда сегодня была тренировка"}`),
		toolCall("get_journal", `{}`),
		openrouter.Message{Content: `{"answer":"тренировка 09:45–10:21","facts":["14.12 09:45–10:21 тренировка"],"missing":""}`},
		openrouter.Message{Content: "Зал был 09:45–10:21."},
	)
	withHelper(svc)
	svc.TasksBase = fakeTasks(t)
	tell(t, svc, "во сколько был зал?")
	settle(t, svc)
	if len(llm.asked) != 4 || len(core.sent) != 1 || core.sent[0].Text != "Зал был 09:45–10:21." {
		t.Fatalf("%d calls, sent %+v", len(llm.asked), core.sent)
	}
	main, small := llm.asked[0], llm.asked[1]
	if main.Model != "m" || !slices.Contains(toolNames(main), "delegate") {
		t.Errorf("the main model is offered the helper: %q %v", main.Model, toolNames(main))
	}
	if small.Model != "small" || small.Messages[1].Content != "когда сегодня была тренировка" || !strings.Contains(small.Messages[0].Content, "Ты — помощник основной модели") {
		t.Errorf("the helper call: %q %+v", small.Model, small.Messages)
	}
	given := toolNames(small)
	for _, name := range []string{"get_journal", "read_chat", "tasks_list_day"} {
		if !slices.Contains(given, name) {
			t.Errorf("the helper has no %s: %v", name, given)
		}
	}
	for _, name := range []string{"delegate", "tasks_create_task", "tasks_mark", "edit_message", "log_meal", "save_workout", "web_search", "update_profile", "open_skill"} {
		if slices.Contains(given, name) {
			t.Errorf("the helper was given %s", name)
		}
	}
	if got := lastOf(llm.asked[3]); got.Role != "tool" || !strings.Contains(got.Content, `"status":"ok"`) || !strings.Contains(got.Content, "тренировка 09:45–10:21") {
		t.Errorf("what the main model reads back: %+v", got)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	var asked, read, told bool
	for _, step := range core.steps {
		asked = asked || (step.Kind == react.StepModel && step.Name == "small" && step.Title == worklog.PurposeHelper)
		read = read || (step.Name == "get_journal" && strings.HasPrefix(step.Title, "Помощник: Смотрю журнал"))
		told = told || (step.Name == "delegate" && strings.HasPrefix(step.Title, "Поручаю помощнику") && step.Summary == "тренировка 09:45–10:21")
	}
	if !asked || !read || !told {
		t.Errorf("the run log: asked %v, read %v, told %v: %+v", asked, read, told, core.steps)
	}
}

type noHelper struct{ react.LLM }

func (n noHelper) Chat(ctx context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	if in.Model == "small" {
		return openrouter.Message{}, &openrouter.HTTPError{Status: 429, Body: "rate limit"}
	}
	return n.LLM.Chat(ctx, in)
}

func TestAHelperThatFailsDoesNotBreakTheAnswer(t *testing.T) {
	core := gym()
	svc, llm, _ := stand(t, core,
		toolCall("delegate", `{"task":"когда сегодня была тренировка"}`),
		openrouter.Message{Content: "Зал был 09:45–10:21."},
	)
	withHelper(svc)
	svc.LLM = noHelper{llm}
	tell(t, svc, "во сколько был зал?")
	settle(t, svc)
	if len(core.sent) != 1 || core.sent[0].Text != "Зал был 09:45–10:21." {
		t.Fatalf("sent %+v", core.sent)
	}
	if got := lastOf(llm.asked[1]); !strings.Contains(got.Content, `"status":"failed"`) || !strings.Contains(got.Content, "сделай это сам") {
		t.Errorf("%+v", got)
	}
}

func TestNoHelperIsOfferedWhenItIsOffOrIsTheModelItself(t *testing.T) {
	for name, model := range map[string]string{"off": "", "the same model": "m"} {
		t.Run(name, func(t *testing.T) {
			svc, llm, _ := stand(t, gym(), openrouter.Message{Content: "Зал был 09:45–10:21."})
			svc.Cfg.LLMHelperModel = model
			tell(t, svc, "во сколько был зал?")
			settle(t, svc)
			if len(llm.asked) == 0 || slices.Contains(toolNames(llm.asked[0]), "delegate") {
				t.Errorf("tools %v", toolNames(llm.asked[0]))
			}
		})
	}
}
