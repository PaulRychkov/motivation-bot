package gate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

type oracle struct {
	answers []string
	asked   []openrouter.ChatRequest
}

func (o *oracle) ask(_ context.Context, _ string, req openrouter.ChatRequest) (openrouter.Message, error) {
	o.asked = append(o.asked, req)
	if len(o.answers) == 0 {
		return openrouter.Message{}, errors.New("openrouter 429 Too Many Requests")
	}
	next := o.answers[0]
	o.answers = o.answers[1:]
	return openrouter.Message{Content: next}, nil
}

func keeper(o *oracle, said ...string) *Keeper {
	return &Keeper{Ask: o.ask, Model: "judge", Prompt: "проверь", Order: models.Order{ID: uuid.New(), Said: said}, Dialog: "[17.12 00:32] Павел: " + strings.Join(said, " ")}
}

func TestADoneReplyGetsAPermitForExactlyItsText(t *testing.T) {
	o := &oracle{answers: []string{`{"asks":"одно число","false":"нет.","done":true,"missing":""}`}}
	r, err := keeper(o, "Одно число вес 3 кремобонов").Rule(context.Background(), nil, " 105 ")
	if err != nil || !r.Passed() {
		t.Fatalf("ruling %+v, %v", r, err)
	}
	if !r.Permit.Covers("105") || r.Permit.Covers("105 г") {
		t.Errorf("the permit must cover the checked text and nothing else: %+v", r.Permit)
	}
	if len(o.asked) != 1 {
		t.Errorf("one question to the judge, got %d", len(o.asked))
	}
}

func TestAnUndoneReplyIsHeldWithWhatIsMissing(t *testing.T) {
	for answer, want := range map[string]string{
		`{"done":false,"missing":"в ответе вся таблица еды вместо одного числа"}`:   "в ответе вся таблица еды вместо одного числа",
		`{"done":false,"false":"написано «исправил», а запись не менялась"}`:        "написано «исправил», а запись не менялась",
		`{"done":true,"false":"написано «записал», а вызова не было","missing":""}`: "написано «записал», а вызова не было",
		`{"done":false}`: notDone,
	} {
		o := &oracle{answers: []string{answer}}
		r, err := keeper(o, "Одно число вес 3 кремобонов").Rule(context.Background(), nil, "Кремобон 282 г, печенье 97 г")
		if err != nil || r.Passed() || len(r.Reasons) != 1 || r.Reasons[0] != want {
			t.Errorf("%s: ruling %+v, %v", answer, r, err)
		}
		if note := Note(r); !strings.Contains(note, want) {
			t.Errorf("note %q", note)
		}
	}
}

func TestNothingToSendIsHeldWithoutAskingTheJudge(t *testing.T) {
	o := &oracle{}
	r, err := keeper(o, "привет").Rule(context.Background(), nil, "  ")
	if err != nil || r.Passed() || r.Reasons[0] != emptyReply || len(o.asked) != 0 {
		t.Fatalf("ruling %+v, %v, asked %d", r, err, len(o.asked))
	}
}

func TestTheJudgeSeesTheWordsTheStateTheToolsAndTheReply(t *testing.T) {
	o := &oracle{answers: []string{`{"done":true}`}}
	calls := []models.ToolCall{
		{Tool: "edit_meal", Input: `{"meal":"1a2b3c4d"}`, Output: "Было 900 ккал, стало 753 ккал."},
		{Tool: "open_page", Input: `{"url":"https://example.org"}`, Output: "страница не открылась", Failed: true},
	}
	k := keeper(o, "Ложный вес", "Веб поиск")
	k.State = "## Сейчас\n19:40"
	if _, err := k.Rule(context.Background(), calls, "3 кремобона — 105 г"); err != nil {
		t.Fatal(err)
	}
	asked := o.asked[0].Messages[1].Content
	for _, want := range []string{"19:40", "Ложный вес\nВеб поиск", "edit_meal", "стало 753 ккал", "open_page {\"url\":\"https://example.org\"}" + failedMark, "3 кремобона — 105 г"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the judge did not see %q:\n%s", want, asked)
		}
	}
	if o.asked[0].Messages[0].Content != "проверь" {
		t.Errorf("system prompt %q", o.asked[0].Messages[0].Content)
	}
}

func TestTheLatestCallsAreShownFirstWhenThereAreTooMany(t *testing.T) {
	var calls []models.ToolCall
	for range 10 {
		calls = append(calls, models.ToolCall{Tool: "get_journal", Output: strings.Repeat("я", outputShown)})
	}
	calls = append(calls, models.ToolCall{Tool: "log_meal", Output: "Записано"})
	text := callsText(calls, shownInAll, outputShown)
	if !strings.Contains(text, "log_meal") || !strings.HasPrefix(text, "(ещё вызовов раньше: ") {
		t.Errorf("%.200s", text)
	}
}

func TestWithoutAJudgeNothingPasses(t *testing.T) {
	o := &oracle{}
	r, err := keeper(o, "привет").Rule(context.Background(), nil, "Привет!")
	if err == nil || r.Passed() {
		t.Fatalf("a reply passed without a judge: %+v", r)
	}
}

func TestAnAnswerThatIsNotJSONIsAskedAgain(t *testing.T) {
	o := &oracle{answers: []string{"выполнено", `{"done":true}`}}
	r, err := keeper(o, "привет").Rule(context.Background(), nil, "Привет!")
	if err != nil || !r.Passed() || len(o.asked) != 2 {
		t.Fatalf("ruling %+v, %v, asked %d", r, err, len(o.asked))
	}
}
