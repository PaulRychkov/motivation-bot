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
	o := &oracle{answers: []string{`{"done":true,"missing":""}`}}
	r, err := keeper(o, "Одно число вес 3 кремобонов").Rule(context.Background(), Work{}, " 105 ")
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
	o := &oracle{answers: []string{`{"done":false,"missing":"Павел просил одно число, а в ответе вся таблица еды."}`}}
	r, err := keeper(o, "Одно число вес 3 кремобонов").Rule(context.Background(), Work{}, "Кремобон 282 г, печенье 97 г, каша 213 г")
	if err != nil || r.Passed() {
		t.Fatalf("ruling %+v, %v", r, err)
	}
	if len(r.Reasons) != 1 || !strings.Contains(r.Reasons[0], "одно число") {
		t.Errorf("reasons %v", r.Reasons)
	}
	if note := Note(r); !strings.Contains(note, "одно число") || !strings.Contains(note, "не выполняет просьбу") {
		t.Errorf("note %q", note)
	}
}

func TestAnEmptyVerdictStillHolds(t *testing.T) {
	o := &oracle{answers: []string{`{"done":false}`}}
	r, err := keeper(o, "сколько весит упаковка").Rule(context.Background(), Work{}, "Записано.")
	if err != nil || r.Passed() || len(r.Reasons) != 1 || r.Reasons[0] != notDone {
		t.Fatalf("ruling %+v, %v", r, err)
	}
}

func TestNothingToSendIsHeldWithoutAskingTheJudge(t *testing.T) {
	o := &oracle{}
	r, err := keeper(o, "привет").Rule(context.Background(), Work{}, "  ")
	if err != nil || r.Passed() || r.Reasons[0] != emptyReply || len(o.asked) != 0 {
		t.Fatalf("ruling %+v, %v, asked %d", r, err, len(o.asked))
	}
}

func TestACardAloneIsJudgedToo(t *testing.T) {
	o := &oracle{answers: []string{`{"done":true}`}}
	work := Work{Shown: []string{"Еда за 17 декабря\nомлет — ≈150 г — 225 ккал"}}
	r, err := keeper(o, "Сегодня омлет").Rule(context.Background(), work, "")
	if err != nil || !r.Passed() || !r.Permit.Covers("") {
		t.Fatalf("ruling %+v, %v", r, err)
	}
	if asked := o.asked[0].Messages[1].Content; !strings.Contains(asked, "омлет — ≈150 г") || !strings.Contains(asked, "только карточка") {
		t.Errorf("the judge did not see the card: %s", asked)
	}
}

func TestTheJudgeSeesTheWordsTheToolsAndTheReply(t *testing.T) {
	o := &oracle{answers: []string{`{"done":true}`}}
	work := Work{
		Effects: []models.OrderEffect{{Tool: "revise_meal", Input: `{"item":"кремобон"}`, Output: `{"answer":"753 ккал"}`}},
		Reads:   []string{"find_brand кремобон: 35 г штука"},
		Failed:  []Failure{{Title: "Поиск марки", Why: "страница не открылась"}},
	}
	if _, err := keeper(o, "Ложный вес", "Веб поиск").Rule(context.Background(), work, "3 кремобона — 105 г"); err != nil {
		t.Fatal(err)
	}
	asked := o.asked[0].Messages[1].Content
	for _, want := range []string{"Ложный вес\nВеб поиск", "revise_meal", "753 ккал", "35 г штука", "страница не открылась", "3 кремобона — 105 г"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the judge did not see %q:\n%s", want, asked)
		}
	}
	if o.asked[0].Messages[0].Content != "проверь" {
		t.Errorf("system prompt %q", o.asked[0].Messages[0].Content)
	}
}

func TestWithoutAJudgeNothingPasses(t *testing.T) {
	o := &oracle{}
	r, err := keeper(o, "привет").Rule(context.Background(), Work{}, "Привет!")
	if err == nil || r.Passed() {
		t.Fatalf("a reply passed without a judge: %+v", r)
	}
}

func TestAnAnswerThatIsNotJSONIsAskedAgain(t *testing.T) {
	o := &oracle{answers: []string{"выполнено", `{"done":true}`}}
	r, err := keeper(o, "привет").Rule(context.Background(), Work{}, "Привет!")
	if err != nil || !r.Passed() || len(o.asked) != 2 {
		t.Fatalf("ruling %+v, %v, asked %d", r, err, len(o.asked))
	}
}

func TestATableOfFoodNeedsWords(t *testing.T) {
	o := &oracle{}
	work := Work{Shown: []string{"Еда за 22.12"}, Effects: []models.OrderEffect{{Tool: "log_meal"}}}
	r, err := keeper(o, "Сегодня торт и капучино").Rule(context.Background(), work, "")
	if err != nil || r.Passed() || len(o.asked) != 0 {
		t.Fatalf("a table without a word passed: %+v, %v", r, err)
	}
}

func TestARequestToCheckTheRecordIsCutFromTheAnswer(t *testing.T) {
	const phrase = "Если торт весил иначе — скажи."
	o := &oracle{answers: []string{`{"about_food":true,"asks_back":["` + phrase + `"],"done":true}`}}
	r, err := keeper(o, "это бред").Rule(context.Background(), Work{}, "Торт взял 120 г, обычный кусок. "+phrase)
	if err != nil || !r.Passed() || r.Text != "Торт взял 120 г, обычный кусок." || !r.Permit.Covers(r.Text) {
		t.Fatalf("ruling %+v, %v", r, err)
	}
}

func TestAnAnswerThatOnlyAsksBackIsHeld(t *testing.T) {
	const phrase = "Что именно тебе кажется нереалистичным?"
	o := &oracle{answers: []string{`{"asks_back":"` + phrase + `","done":true}`}}
	r, err := keeper(o, "это бред").Rule(context.Background(), Work{}, phrase)
	if err != nil || r.Passed() || r.Reasons[0] != onlyAsksBack {
		t.Fatalf("ruling %+v, %v", r, err)
	}
}

func TestAQuestionWithButtonsKeepsItsWords(t *testing.T) {
	const question = "Какой торт ты ел?"
	o := &oracle{answers: []string{`{"asks_back":["` + question + `"],"done":true}`}}
	r, err := keeper(o, "съел торт").Rule(context.Background(), Work{Asking: true}, question)
	if err != nil || !r.Passed() || r.Text != question {
		t.Fatalf("ruling %+v, %v", r, err)
	}
}

func TestAnAnswerAboutFoodWaitsForTheRecordToBeRepaired(t *testing.T) {
	const gap = "капучино: он сказал 0.3, в таблице 93 г"
	passes := `{"about_food":true,"done":true}`
	o := &oracle{answers: []string{passes, passes, passes, passes, `{"about_food":false,"done":true}`}}
	k := keeper(o, "откуда столько калорий")
	k.Gaps = []string{gap}
	for range pressesMost {
		r, err := k.Rule(context.Background(), Work{}, "Капучино 37 ккал.")
		if err != nil || r.Passed() || !r.Act || !strings.Contains(r.Reasons[0], gap) {
			t.Fatalf("ruling %+v, %v", r, err)
		}
	}
	if r, err := k.Rule(context.Background(), Work{}, "Капучино 37 ккал."); err != nil || !r.Passed() {
		t.Fatalf("the judge has the last word after %d holds: %+v, %v", pressesMost, r, err)
	}
	tried := keeper(o, "откуда столько калорий")
	tried.Gaps = []string{gap}
	if r, err := tried.Rule(context.Background(), Work{Failed: []Failure{{Tool: "revise_meal", Title: "Правка еды", Why: "нет такой строки"}}}, "Капучино исправить не вышло."); err != nil || !r.Passed() {
		t.Fatalf("a refused repair is explained to him: %+v, %v", r, err)
	}
	other := keeper(o, "какая завтра погода")
	other.Gaps = []string{gap}
	if r, err := other.Rule(context.Background(), Work{}, "Завтра снег."); err != nil || !r.Passed() {
		t.Fatalf("an answer about something else is not held: %+v, %v", r, err)
	}
}
