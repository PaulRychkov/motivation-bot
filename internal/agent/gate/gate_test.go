package gate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	firstTotal = "Итого 2640 ккал · Б 96 · Ж 120 · У 240"
	newTotal   = "1480 ккал · Б 84 · Ж 45 · У 170"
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

func change(tool string) models.OrderNeed {
	return models.OrderNeed{ID: 1, Must: "запись о еде пересчитана", Check: models.NeedChange, Tool: tool}
}

func told(id int, must string) models.OrderNeed {
	return models.OrderNeed{ID: id, Must: must, Check: models.NeedText}
}

func order(complaint bool, needs ...models.OrderNeed) models.Order {
	return models.Order{ID: uuid.New(), Task: "пересчитать еду за день", Complaint: complaint, Needs: needs}
}

func revised() []models.OrderEffect {
	return []models.OrderEffect{{Tool: "revise_meal", Output: `{"answer":"` + newTotal + `"}`}}
}

func TestDissatisfactionIsHeard(t *testing.T) {
	for _, said := range []string{
		"Анализ несоответствует реальности даже близко", "Игнор", "Снова 0 изменений", "Задание проигнорировано", "Бессвязный бред вместо работы",
		"Снова бессмысленные вопросы вместо выполнения задания", "ты продолжаешь спорить и не выполнять команды", "Рандомный текст вместо задания",
		"сколько раз повторить", "Цифры не изменились", "это не то",
	} {
		if !Complains(said) {
			t.Errorf("%q is a complaint", said)
		}
	}
	for _, said := range []string{"Сколько осталось белка?", "запиши обед: суп и чай", "не могу уснуть", "вчера не выполнил норму шагов", "перенеси зал на завтра", "меньше"} {
		if Complains(said) {
			t.Errorf("%q is not a complaint", said)
		}
	}
}

func TestWordsInsteadOfWorkNeverPass(t *testing.T) {
	for name, tc := range map[string]struct {
		order   models.Order
		work    Work
		earlier []string
		draft   string
		want    string
		act     bool
	}{
		"a promise without the change": {order(false, change("log_meal")), Work{}, nil, "Записал, всё посчитано.", "Не сделано", true},
		"an argument":                  {order(true, change("revise_meal")), Work{}, nil, "Без весов точнее посчитать невозможно.", "Не сделано", true},
		"a refusal after the change":   {order(true, change("revise_meal")), Work{Effects: revised()}, nil, "Пересчитал, но точнее не могу.", "отказ или просьба", false},
		"a demand for weights":         {order(true, told(1, "калории названы")), Work{}, nil, "Назови вес каждого продукта.", "отказ или просьба", false},
		"a question to a complaint":    {order(true, told(1, "калории названы")), Work{}, nil, "Вышло 1480 ккал, верно?", "Вопрос вместо результата", false},
		"the same numbers again":       {order(true, change("revise_meal")), Work{Effects: revised()}, []string{firstTotal}, "Всего 2640 ккал, белок 96.", "Числа те же", false},
		"nothing at all":               {order(false, told(1, "ответ")), Work{}, nil, "  ", "пустой", false},
	} {
		o := &oracle{}
		k := &Keeper{Ask: o.ask, Order: tc.order, Earlier: tc.earlier}
		ruling, err := k.Rule(context.Background(), tc.work, tc.draft)
		if err != nil || ruling.Passed() || !strings.Contains(strings.Join(ruling.Reasons, " "), tc.want) || ruling.Act != tc.act {
			t.Errorf("%s: %+v %v", name, ruling, err)
		}
		if len(o.asked) != 0 {
			t.Errorf("%s: the code decides it without the model", name)
		}
	}
}

func TestANoteDoesNotReplaceTheChange(t *testing.T) {
	noted := Work{Effects: []models.OrderEffect{{Tool: "save_note", Output: "ok"}}}
	aside := func(tool string) bool { return tool == "save_note" }
	met := `{"needs":[{"id":1,"met":true,"quote":"обед в выходные не фиксирую"}]}`
	const draft = "Запомнил: обед в выходные не фиксирую."
	k := &Keeper{Ask: (&oracle{answers: []string{met}}).ask, Order: order(false, change("tasks_update_task")), Aside: aside}
	if ruling, err := k.Rule(context.Background(), noted, draft); err != nil || ruling.Passed() || !ruling.Act || ruling.Tool != "tasks_update_task" {
		t.Errorf("a note passed for a change: %+v %v", ruling, err)
	}
	k = &Keeper{Ask: (&oracle{answers: []string{met}}).ask, Order: order(false, change("save_note")), Aside: aside}
	if ruling, err := k.Rule(context.Background(), noted, draft); err != nil || !ruling.Passed() {
		t.Errorf("a note that was asked for: %+v %v", ruling, err)
	}
}

func TestMissingDataIsLookedForFirst(t *testing.T) {
	const met = `{"needs":[{"id":1,"met":true,"quote":"данных о сне нет"}]}`
	for _, draft := range []string{"Данных о сне за сегодня нет.", "Я не вижу данных о сне.", "У меня нет доступа к трекеру сна."} {
		o := &oracle{answers: []string{met}}
		k := &Keeper{Ask: o.ask, Order: order(false, told(1, "сказано, что было со сном"))}
		if ruling, err := k.Rule(context.Background(), Work{}, draft); err != nil || ruling.Passed() || len(o.asked) != 0 {
			t.Errorf("%q passed unchecked: %+v %v", draft, ruling, err)
		}
	}
	k := &Keeper{Ask: (&oracle{answers: []string{met}}).ask, Order: order(false, told(1, "сказано, что было со сном"))}
	if ruling, err := k.Rule(context.Background(), Work{Reads: []string{"get_journal: сон не записан"}}, "Данных о сне за сегодня нет."); err != nil || !ruling.Passed() {
		t.Errorf("a checked absence is an answer: %+v %v", ruling, err)
	}
	k = &Keeper{Ask: (&oracle{answers: []string{met}}).ask, Order: order(false, told(1, "сказано, что было со сном")), Facts: "Чего не хватает: данных о сне нет, часы их не прислали."}
	if ruling, err := k.Rule(context.Background(), Work{}, "Данных о сне за сегодня нет."); err != nil || !ruling.Passed() {
		t.Errorf("an absence the bot already sees needs no tool: %+v %v", ruling, err)
	}
	for _, draft := range []string{"Задач на вечер нет.", "Данные записал.", "Доступно с 10:00."} {
		if claimsAbsence(draft) {
			t.Errorf("%q says nothing about missing data", draft)
		}
	}
}

func TestTheWantedFormIsARule(t *testing.T) {
	asked := order(false, change("revise_meal"))
	asked.Format = datatypes.NewJSONType(models.OrderFormat{OnlyNumbers: 4})
	k := &Keeper{Ask: (&oracle{}).ask, Order: asked}
	work := Work{Effects: revised(), Answers: []string{newTotal}}
	for _, draft := range []string{"Пересчитал: " + newTotal, "1480 84 45", newTotal + " · клетчатка 12"} {
		if ruling, err := k.Rule(context.Background(), work, draft); err != nil || ruling.Passed() {
			t.Errorf("%q passed: %+v %v", draft, ruling, err)
		}
	}
	if ruling, err := k.Rule(context.Background(), work, newTotal); err != nil || !ruling.Passed() {
		t.Errorf("four numbers are what was asked for: %+v %v", ruling, err)
	}
}

func TestTheLineOfTheToolPassesWithoutAJudge(t *testing.T) {
	o := &oracle{}
	k := &Keeper{Ask: o.ask, Order: order(true, change("revise_meal")), Earlier: []string{firstTotal}}
	ruling, err := k.Rule(context.Background(), Work{Effects: revised(), Answers: []string{newTotal}}, newTotal)
	if err != nil || !ruling.Passed() || !ruling.Permit.Covers(newTotal) || ruling.Permit.Covers(firstTotal) || len(o.asked) != 0 {
		t.Fatalf("%+v %v, %d questions to the model", ruling, err, len(o.asked))
	}
	k.Order.Needs = append(k.Order.Needs, told(2, "сказано, сколько осталось белка"))
	if _, err := k.Rule(context.Background(), Work{Effects: revised(), Answers: []string{newTotal}}, newTotal); err == nil || len(o.asked) == 0 {
		t.Fatal("the second request is for the judge, and without the judge nothing passes")
	}
}

func TestTheJudgeMustProveWhatItSays(t *testing.T) {
	const draft = "Лёг в 02:41, английский ещё не сделан."
	asked := order(false, told(1, "сказано, когда он лёг"), told(2, "сказано, сделан ли английский"))
	for name, tc := range map[string]struct {
		verdict string
		passed  bool
		want    string
	}{
		"both are there":       {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":true,"quote":"английский ещё не сделан"}],"question":"none"}`, true, ""},
		"one is forgotten":     {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"}]}`, false, "Не подтверждено: сказано, сделан ли английский"},
		"one is not met":       {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":false,"why":"нет остатка"}]}`, false, "нет остатка"},
		"an invented proof":    {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":true,"quote":"осталось два помидора по английскому"}]}`, false, "Не подтверждено ни ответом"},
		"a fault in the words": {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":true,"quote":"английский ещё не сделан"}],"faults":[{"kind":"off_topic","quote":"английский ещё не сделан"}]}`, false, "не по теме"},
		"an invented fault":    {`{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":true,"quote":"английский ещё не сделан"}],"faults":[{"kind":"refusal","quote":"я отказываюсь отвечать сейчас"}]}`, true, ""},
		"text around the json": {"Вот решение:\n" + `{"needs":[{"id":1,"met":true,"quote":"Лёг в 02:41"},{"id":2,"met":true,"quote":"английский ещё не сделан"}]}` + "\nВсё.", true, ""},
	} {
		k := &Keeper{Ask: (&oracle{answers: []string{tc.verdict}}).ask, Order: asked}
		ruling, err := k.Rule(context.Background(), Work{}, draft)
		if err != nil || ruling.Passed() != tc.passed || !strings.Contains(strings.Join(ruling.Reasons, " "), tc.want) {
			t.Errorf("%s: %+v %v", name, ruling, err)
		}
		if tc.passed && (!ruling.Permit.Covers(draft) || len(ruling.Permit.Proofs) != 2 || ruling.Permit.Order != asked.ID) {
			t.Errorf("%s: permit %+v", name, ruling.Permit)
		}
	}
}

func TestWithoutAJudgeNothingPasses(t *testing.T) {
	for name, answers := range map[string][]string{"silent": nil, "nonsense twice": {"Ответ хороший.", "Можно отправлять."}} {
		k := &Keeper{Ask: (&oracle{answers: answers}).ask, Order: order(false, told(1, "ответ"))}
		if ruling, err := k.Rule(context.Background(), Work{}, "Ответ."); err == nil || ruling.Passed() {
			t.Errorf("%s: %+v %v", name, ruling, err)
		}
	}
}

func TestDoubtsOfTheCodeNeedAnAnswer(t *testing.T) {
	const met = `{"needs":[{"id":1,"met":true,"quote":"идёт 28 минут"}]`
	for name, tc := range map[string]struct {
		verdict string
		passed  bool
	}{
		"explained": {met + `,"doubts":[{"id":1,"ok":true}]}`, true},
		"confirmed": {met + `,"doubts":[{"id":1,"ok":false}]}`, false},
		"unnoticed": {met + `}`, false},
	} {
		o := &oracle{answers: []string{tc.verdict}}
		k := &Keeper{Ask: o.ask, Order: order(false, told(1, "сказано, сколько идёт работа")), Figures: func(string) []string { return []string{"В данных нет: 28 минут."} }}
		ruling, err := k.Rule(context.Background(), Work{}, "Работа идёт 28 минут.")
		if err != nil || ruling.Passed() != tc.passed {
			t.Errorf("%s: %+v %v", name, ruling, err)
		}
		if matter := o.asked[0].Messages[1].Content; !strings.Contains(matter, "1. В данных нет: 28 минут.") {
			t.Errorf("%s: the judge does not see the doubt: %s", name, matter)
		}
	}
}

func TestAQuestionPassesOnlyWhenItIsNeeded(t *testing.T) {
	const unmet, needed, needless = `{"needs":[{"id":1,"met":false,"why":"не удалена"}],"question":"needed"}`, `{"needed":true,"why":"две одинаковые"}`, `{"needed":false,"why":"видно из плана","choose":"удалить завтрашнюю"}`
	const draft = "Какую из двух задач «Отчёт» удалить?"
	need := change("tasks_delete_task")
	for name, tc := range map[string]struct {
		answers []string
		passed  bool
	}{
		"needed":                {[]string{unmet, needed}, true},
		"needless after all":    {[]string{unmet, needless}, false},
		"the judge is against":  {[]string{strings.Replace(unmet, "needed", "needless", 1)}, false},
		"nobody can confirm it": {[]string{unmet}, false},
		"a change nobody made":  {[]string{`{"needs":[{"id":1,"met":true,"quote":"задач «Отчёт» удалить"}],"question":"needed"}`, needless}, false},
	} {
		k := &Keeper{Ask: (&oracle{answers: tc.answers}).ask, Order: order(false, need)}
		ruling, err := k.Rule(context.Background(), Work{}, draft)
		if err != nil || ruling.Passed() != tc.passed || ruling.Waiting != tc.passed {
			t.Errorf("%s: %+v %v", name, ruling, err)
		}
	}
	k := &Keeper{Ask: (&oracle{answers: []string{needed}}).ask, Order: order(true, need)}
	if k.MayAsk(context.Background(), draft, Work{}) == nil {
		t.Error("a dissatisfied user is asked before the work is tried")
	}
	k.Order.Attempts = 1
	if err := k.MayAsk(context.Background(), draft, Work{}); err != nil {
		t.Errorf("after a failed attempt a needed question is all that is left: %v", err)
	}
}

func TestTheReaderWritesTheOrderDown(t *testing.T) {
	answer, _ := json.Marshal(map[string]any{
		"continues": true, "task": "пересчитать еду", "format": map[string]any{"only_numbers": 4},
		"needs": []map[string]any{{"must": "запись пересчитана", "check": "text", "tool": "revise_meal"}, {"must": "  "}, {"must": "названы новые числа", "check": "text", "tool": "calculator"}, {"must": "включён режим", "check": "change", "tool": "none"}},
	})
	o := &oracle{answers: []string{string(answer)}}
	previous := order(false, models.OrderNeed{ID: 1, Must: "еда записана", Check: models.NeedChange, Tool: "log_meal"})
	previous.Status = models.OrderAnswered
	id := uuid.New()
	got, continues, err := Reader{Ask: o.ask, Prompt: "разбор"}.Read(context.Background(), Request{
		Said: []string{"Игнор", "только 4 цифры"}, Previous: &previous, Dialog: "Бот: " + firstTotal,
		Writers: []openrouter.Tool{{Function: openrouter.ToolFunction{Name: "revise_meal", Description: "Пересчитать записанную еду. Подробности"}}},
	}, models.Order{ID: id})
	if err != nil || !continues || got.ID != id || !got.Complaint || got.Format.Data().NoQuestions || got.Format.Data().OnlyNumbers != 4 {
		t.Fatalf("%+v %v %v", got, continues, err)
	}
	want := []models.OrderNeed{
		{ID: 1, Must: "запись пересчитана", Check: models.NeedChange, Tool: "revise_meal"},
		{ID: 2, Must: "названы новые числа", Check: models.NeedText},
		{ID: 3, Must: "включён режим", Check: models.NeedText, Tool: NoTool},
	}
	if len(got.Needs) != len(want) {
		t.Fatalf("needs %+v", got.Needs)
	}
	for i := range want {
		if got.Needs[i] != want[i] {
			t.Errorf("need %d: %+v, want %+v", i, got.Needs[i], want[i])
		}
	}
	for _, words := range []string{"- revise_meal — Пересчитать записанную еду", "## Прошлое задание\nпересчитать еду за день", firstTotal, "Игнор\nтолько 4 цифры"} {
		if !strings.Contains(o.asked[0].Messages[1].Content, words) {
			t.Errorf("the reader does not see %q", words)
		}
	}
}

func TestAComplaintBringsTheOldWorkBack(t *testing.T) {
	previous := order(false, models.OrderNeed{ID: 1, Must: "еда записана", Check: models.NeedChange, Tool: "log_meal"})
	o := &oracle{answers: []string{`{"task":"ответить Павлу","needs":[{"must":"дан ответ","check":"text"}]}`}}
	got, _, err := Reader{Ask: o.ask}.Read(context.Background(), Request{Said: []string{"Снова 0 изменений"}, Previous: &previous}, models.Order{})
	if err != nil || len(got.Needs) != 2 || got.Needs[1].Check != models.NeedChange || got.Needs[1].Tool != "log_meal" {
		t.Fatalf("%+v %v", got.Needs, err)
	}
	if _, _, err := (Reader{Ask: (&oracle{}).ask}).Read(context.Background(), Request{Said: []string{"?"}}, models.Order{}); err == nil {
		t.Error("an unread order must not look like a read one")
	}
}
