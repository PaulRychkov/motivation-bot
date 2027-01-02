package gate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const allDone = `{"asks":[{"what":"просьба","done":true}]}`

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
	o := &oracle{answers: []string{allDone}}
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

func TestAReplyIsHeldForEveryUnconfirmedPart(t *testing.T) {
	draft := "Перенёс сборы на 07:02. Норма глубокого сна два часа. Завтра зал. Выпей воды."
	for name, c := range map[string]struct {
		answer string
		want   []string
		spare  string
	}{
		"an undone wish":        {`{"asks":[{"what":"перенести сборы","done":false,"why":"старые сборы остались на 06:40"}]}`, []string{"Не сделано: перенести сборы — старые сборы остались на 06:40"}, ""},
		"an unasked change":     {`{"asks":[{"what":"сборы","done":true}],"changes":[{"did":"«Работа» изменена во все будни","asked":"","ok":false}]}`, []string{"Сделано не то, о чём он просил: «Работа» изменена во все будни"}, draft},
		"an untrue claim":       {`{"asks":[{"what":"сборы","done":true}],"claims":[{"says":"Норма глубокого сна два часа","from":"world","proof":"обычно 13–23 % ночи","ok":false}]}`, []string{"Неверно или без основания: «Норма глубокого сна два часа» — обычно 13–23 % ночи"}, "Перенёс сборы на 07:02. Завтра зал. Выпей воды."},
		"a claim from nowhere":  {`{"claims":[{"says":"Завтра зал","from":"none","ok":true}]}`, []string{"Неверно или без основания: «Завтра зал»"}, "Перенёс сборы на 07:02. Норма глубокого сна два часа. Выпей воды."},
		"extra and an untruth":  {`{"claims":[{"says":"«Завтра зал»","from":"data","ok":false}],"extra":["Выпей воды."]}`, []string{"Неверно или без основания: «Завтра зал»"}, "Перенёс сборы на 07:02. Норма глубокого сна два часа."},
		"undone and said so":    {`{"asks":[{"what":"балл за сон","by":"call","done":false,"told":true}],"claims":[{"says":"Завтра зал","from":"data","ok":false}]}`, []string{"Не сделано: балл за сон", "Неверно или без основания: «Завтра зал»"}, "Перенёс сборы на 07:02. Норма глубокого сна два часа. Выпей воды."},
		"undone and an untruth": {`{"asks":[{"what":"сборы","done":false}],"claims":[{"says":"Завтра зал","from":"data","ok":false}]}`, []string{"Не сделано: сборы", "Неверно или без основания: «Завтра зал»"}, ""},
		"nothing but the tail":  {`{"claims":[{"says":"Перенёс сборы на 07:02","from":"data","ok":false},{"says":"Норма глубокого сна два часа","from":"none","ok":false}]}`, []string{"Неверно или без основания: «Перенёс сборы на 07:02»", "Неверно или без основания: «Норма глубокого сна два часа»"}, ""},
		"an unanswered part":    {`{"asks":[{"what":"балл за сон","by":"words","done":false}],"claims":[{"says":"Завтра зал","from":"data","ok":false}]}`, []string{"Не сделано: балл за сон", "Неверно или без основания: «Завтра зал»"}, "Перенёс сборы на 07:02. Норма глубокого сна два часа. Выпей воды."},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := keeper(&oracle{answers: []string{c.answer}}, "перенеси сборы").Rule(context.Background(), nil, draft)
			if err != nil || r.Passed() || !slices.Equal(r.Reasons, c.want) || r.Spare != c.spare {
				t.Fatalf("ruling %+v, %v", r, err)
			}
			for _, want := range c.want {
				if note := Note(r); !strings.Contains(note, want) {
					t.Errorf("note %q", note)
				}
			}
		})
	}
}

func TestOnlyExtraWordsAreCutWithoutAnotherDraft(t *testing.T) {
	o := &oracle{answers: []string{`{"asks":[{"what":"трицепс когда","done":true}],"extra":["И не забудь: до нормы белка ещё 118 г."]}`}}
	r, err := keeper(o, "трицепс когда").Rule(context.Background(), nil, "Завтра, в 07:10.\n\nИ не забудь: до нормы белка ещё 118 г.")
	if err != nil || !r.Passed() || r.Text != "Завтра, в 07:10." || !r.Permit.Covers(r.Text) {
		t.Fatalf("ruling %+v, %v", r, err)
	}
}

func TestAReplyIsNotSentWithoutItsBeginning(t *testing.T) {
	const draft = "Мапа не потокобезопасна. Для редких записей есть sync.Map, для частых — мьютекс.\n\nСледующий вопрос: что такое канал?"
	for extra, want := range map[string]string{
		"Мапа не потокобезопасна.":                                draft,
		"Следующий вопрос: что такое канал?":                      "Мапа не потокобезопасна. Для редких записей есть sync.Map, для частых — мьютекс.",
		"Для редких записей есть sync.Map, для частых — мьютекс.": "Мапа не потокобезопасна. \n\nСледующий вопрос: что такое канал?",
	} {
		o := &oracle{answers: []string{`{"asks":[{"what":"мапа","done":true}],"extra":["` + extra + `"]}`}}
		r, err := keeper(o, "мапа потокобезопасная да").Rule(context.Background(), nil, draft)
		if err != nil || !r.Passed() || plain(r.Text) != plain(want) {
			t.Errorf("%q: %q, %v", extra, r.Text, err)
		}
	}
}

func TestExtraWordsThatCannotBeCutCleanlyStay(t *testing.T) {
	const draft = "Записал ножку за вчера (62 г, 239 ккал)."
	for _, extra := range []string{"(62 г, 239 ккал)", "совет про воду", draft} {
		o := &oracle{answers: []string{`{"asks":[{"what":"запиши ножку","done":true}],"extra":["` + extra + `"]}`}}
		r, err := keeper(o, "запиши ножку").Rule(context.Background(), nil, draft)
		if err != nil || !r.Passed() || r.Text != draft {
			t.Errorf("%s: ruling %+v, %v", extra, r, err)
		}
	}
}

func TestTheJudgeIsToldWhenTheDraftEchoesAnEarlierReply(t *testing.T) {
	o := &oracle{answers: []string{allDone, allDone}}
	k := keeper(o, "хватит повторять")
	k.Replied = []string{"Чипсы: 40 г, 199 ккал — записано по твоим словам, больше ничего не менял.", "Завтра зал."}
	for draft, echoes := range map[string]bool{
		"Чипсы: 40 г, 199 ккал — записано по твоим словам, ничего не менял.":              true,
		"Состав взят со страницы производителя: 497 ккал на 100 г, порцию ты назвал сам.": false,
	} {
		if _, err := k.Rule(context.Background(), nil, draft); err != nil {
			t.Fatal(err)
		}
		asked := o.asked[len(o.asked)-1].Messages[1].Content
		if strings.Contains(asked, "Замечено программой") != echoes {
			t.Errorf("%s: %s", draft, asked)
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
	o := &oracle{answers: []string{allDone}}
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
	o := &oracle{answers: []string{"выполнено", allDone}}
	r, err := keeper(o, "привет").Rule(context.Background(), nil, "Привет!")
	if err != nil || !r.Passed() || len(o.asked) != 2 {
		t.Fatalf("ruling %+v, %v, asked %d", r, err, len(o.asked))
	}
}

func TestACardMayStandWithoutWords(t *testing.T) {
	for name, c := range map[string]struct {
		draft, answer string
		passed        bool
	}{
		"the record is right":        {"", `{"asks":[{"what":"записать обед","by":"call","done":true}],"extra":["(словами ответа нет: Павел видит карточку записи)"]}`, true},
		"a food is missing":          {"", `{"asks":[{"what":"записать обед","by":"call","done":false,"why":"нет компота"}]}`, false},
		"everything said is extra":   {"Записал обед. Убрать работу из субботы?", `{"asks":[{"what":"записать обед","by":"call","done":true}],"extra":["Записал обед.","Убрать работу из субботы?"]}`, true},
		"something was changed more": {"", `{"asks":[{"what":"записать обед","done":true}],"changes":[{"did":"удалён завтрак","ok":false}]}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			k := keeper(&oracle{answers: []string{c.answer}}, "запиши обед")
			k.Carded = true
			r, err := k.Rule(context.Background(), nil, c.draft)
			if err != nil || r.Passed() != c.passed || r.Text != "" || r.Spare != "" {
				t.Fatalf("ruling %+v, %v", r, err)
			}
		})
	}
}
