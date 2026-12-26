package tools

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/foodphoto"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const formShown = "Форма уже показана Павлу, он видит её целиком:\n%s\nНе пересказывай форму. Если в его сообщении есть вопрос или сведения, которых в форме нет (например, почему так вышло), ответь на это коротко; если сказать сверх формы нечего — ответь одним словом ГОТОВО."

type Desk struct {
	mu     sync.Mutex
	shown  []string
	told   map[string]bool
	brands []searched
}

func (d *Desk) first(what string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.told[what] {
		return false
	}
	if d.told == nil {
		d.told = map[string]bool{}
	}
	d.told[what] = true
	return true
}

func (d *Desk) Cards() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.shown)
}

const (
	stemLength  = 5
	shortWord   = 3
	repeatShare = 0.75
)

var formTalk = stems("записал записано готово отметь отметил форма форме форму выбери выберите пожалуйста поправь исправь нажми кнопки кнопками показал ниже выше можешь нужно если всё так что")

func stems(text string) map[string]bool {
	out := map[string]bool{}
	words := strings.FieldsFunc(strings.ReplaceAll(strings.ToLower(text), "ё", "е"), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range words {
		runes := []rune(w)
		if len(runes) < shortWord && !unicode.IsDigit(runes[0]) {
			continue
		}
		out[string(runes[:min(len(runes), stemLength)])] = true
	}
	return out
}

func (d *Desk) Repeats(text string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.shown) == 0 || strings.Contains(text, "?") {
		return false
	}
	known := stems(strings.Join(d.shown, " "))
	said := stems(text)
	old := 0
	for word := range said {
		if known[word] || formTalk[word] {
			old++
		}
	}
	return float64(old) >= repeatShare*float64(len(said))
}

func (d *Desk) put(text string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shown = append(d.shown, text)
}

type FormScope struct {
	Core    *coreclient.Client
	Tasks   string
	ChatID  int64
	Channel string
	RunID   *uuid.UUID
	Photos  []string
	Now     Clock
	Told    time.Time
	Today   string
	Desk    *Desk
	Silent  bool
	MayAsk  func(ctx context.Context, tool, question string) error

	ReadFood  func(ctx context.Context) []models.FoodWords
	ReadWays  func(ctx context.Context) models.MealWays
	CheckMeal func(ctx context.Context, draft models.MealDraft) (models.FoodCheck, error)
	Appraise  func(ctx context.Context, sheet appraise.Sheet) ([]appraise.Portion, error)

	Shelf   *foodphoto.Shelf
	Said    string
	Asked   string
	Earlier string
	Brands  Brands
	Place   string
	Log     *zap.Logger

	BrandTimeout time.Duration
}

func (s FormScope) open(ctx context.Context, in models.FormOpening) (string, error) {
	in.RunID = s.RunID
	card, err := s.Core.OpenForm(ctx, s.ChatID, s.Channel, in)
	if err != nil {
		return "", err
	}
	s.Desk.put(card.Text)
	return fmt.Sprintf(formShown, card.Text), nil
}

func (s FormScope) ask(ctx context.Context, tool, question string) error {
	if s.MayAsk == nil {
		return nil
	}
	return s.MayAsk(ctx, tool, question)
}

func (s FormScope) told() time.Time {
	if s.Told.IsZero() {
		return s.Now()
	}
	return s.Told
}

func (s FormScope) today() time.Time { return LivedClock(s.told, s.Today)() }

func (s FormScope) late() bool {
	return !s.Told.IsZero() && s.Now().Sub(s.Told) > answeredLate
}

func (s FormScope) pastDay(date string) (string, error) {
	told, lived, date := s.told(), s.today(), strings.TrimSpace(date)
	if date == told.Format(isoDay) {
		date = lived.Format(isoDay)
	}
	if today := lived.Format(isoDay); s.late() && date > today {
		if _, err := time.Parse(isoDay, date); err == nil {
			return "", fmt.Errorf("Павел написал это %s в %s, позже этого дня он рассказать не мог: «сегодня» в его словах — %s; передай верный день и поправь title", dayWords(today), told.Format("15:04"), today)
		}
	}
	day, err := parsePastDay(date, lived)
	return s.inLivedYear(day, lived), err
}

func (s FormScope) inLivedYear(day string, lived time.Time) string {
	at, err := time.Parse(isoDay, day)
	if err != nil || strings.Contains(s.Said, day[:len("2006")]) {
		return day
	}
	for oldest := lived.AddDate(0, -monthsTold, 0); at.Before(oldest); {
		at = at.AddDate(1, 0, 0)
	}
	if moved := at.Format(isoDay); moved <= lived.Format(isoDay) {
		return moved
	}
	return day
}

func (s FormScope) moment(date, clock string) (*time.Time, error) {
	if strings.TrimSpace(clock) == "" {
		return nil, nil
	}
	day, err := s.pastDay(date)
	if err != nil {
		return nil, err
	}
	midnight, err := time.ParseInLocation(isoDay, day, s.told().Location())
	if err != nil {
		return nil, err
	}
	at, err := momentOn(clock, midnight, midnight)
	if err != nil {
		return nil, err
	}
	if _, notClock := ParseClock(clock); notClock == nil && day == s.today().Format(isoDay) && day != s.told().Format(isoDay) {
		if next := at.AddDate(0, 0, 1); !next.After(s.told().Add(mealToldAhead)) {
			at = next
		}
	}
	return &at, nil
}

func (s FormScope) mealMoment(date, clock string) (*time.Time, error) {
	at, err := s.moment(date, clock)
	if err == nil && at == nil && strings.TrimSpace(date) == "" && s.late() {
		told := s.Told
		return &told, nil
	}
	if err != nil || at == nil || strings.TrimSpace(date) != "" {
		return at, err
	}
	if _, notClock := ParseClock(clock); notClock != nil || !at.After(s.told().Add(mealToldAhead)) {
		return at, nil
	}
	earlier := at.AddDate(0, 0, -1)
	return &earlier, nil
}

func (s FormScope) day(said string) (string, error) {
	if strings.TrimSpace(said) == "" {
		return "", nil
	}
	return s.pastDay(said)
}

func listOf(item map[string]any, description string) map[string]any {
	out := map[string]any{"type": "array", "items": item}
	if description != "" {
		out["description"] = description
	}
	return out
}

func NewFormTools(scope FormScope) *Static {
	s := NewStatic()
	if !scope.Silent {
		scope.addChoice(s)
	}
	scope.addWorkout(s)
	scope.addMeal(s)
	return s
}

func (s FormScope) addChoice(to *Static) {
	to.Add("ask_choice",
		"Спросить Павла кнопками: вопрос и от 2 до 12 вариантов, multiple=true — можно отметить несколько. Только когда без его ответа правда нельзя: данных нет нигде и решить сам ты не можешь. Не для тренировки: что он делал в зале в любой день, узнаёт форма ask_workout из навыка sport.",
		obj(map[string]any{
			"question": prop("string", "короткий вопрос"),
			"options":  listOf(prop("string", ""), "варианты, каждый до 40 знаков"),
			"multiple": prop("boolean", "можно выбрать несколько"),
		}, "question", "options"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in models.ChoiceRequest
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if err := s.ask(ctx, "ask_choice", choiceQuestion(in)); err != nil {
				return "", err
			}
			return s.open(ctx, models.FormOpening{Kind: forms.KindChoice, Choice: &in})
		})
}

type workoutArgs struct {
	Date      string      `json:"date"`
	Started   string      `json:"started"`
	Ended     string      `json:"ended"`
	AsPlanned bool        `json:"as_planned"`
	NotDone   bool        `json:"not_done"`
	Groups    []groupArgs `json:"groups"`
}

type groupArgs struct {
	Name      string                     `json:"name"`
	Sets      *int                       `json:"sets"`
	Skipped   bool                       `json:"skipped"`
	Exercises []tasksclient.DoneExercise `json:"exercises"`
}

func (g groupArgs) done() tasksclient.DoneGroup {
	out := tasksclient.DoneGroup{Name: g.Name, Skipped: g.Skipped, Exercises: g.Exercises}
	if g.Sets != nil {
		out.Sets = *g.Sets
		out.Skipped = out.Skipped || (*g.Sets == 0 && len(g.Exercises) == 0)
	}
	return out
}

func (s FormScope) report(ctx context.Context, in workoutArgs, ask bool) (string, error) {
	out := models.WorkoutReport{AsPlanned: in.AsPlanned, NotDone: in.NotDone, Ask: ask}
	for _, g := range in.Groups {
		out.Groups = append(out.Groups, g.done())
	}
	var err error
	if out.StartedAt, err = s.moment(in.Date, in.Started); err != nil {
		return "", fmt.Errorf("started: %w", err)
	}
	if out.EndedAt, err = s.moment(in.Date, in.Ended); err != nil {
		return "", fmt.Errorf("ended: %w", err)
	}
	if out.StartedAt != nil && out.EndedAt != nil && out.EndedAt.Before(*out.StartedAt) {
		next := out.EndedAt.AddDate(0, 0, 1)
		out.EndedAt = &next
	}
	if out.Date, err = s.day(in.Date); err != nil {
		return "", err
	}
	return s.open(ctx, models.FormOpening{Kind: forms.KindWorkout, Workout: &out})
}

func (s FormScope) addWorkout(to *Static) {
	set := obj(map[string]any{"weight": prop("number", "кг"), "reps": prop("integer", "")}, "weight", "reps")
	exercise := obj(map[string]any{
		"name":   prop("string", "упражнение"),
		"sets":   prop("integer", "подходов"),
		"weight": prop("number", "рабочий вес в среднем, кг"),
		"reps":   prop("integer", "повторов в подходе"),
		"by_set": listOf(set, "если он назвал каждый подход отдельно"),
	}, "name")
	group := obj(map[string]any{
		"name":      prop("string", "группа мышц, как в программе"),
		"sets":      prop("integer", "подходов всего, если назвал"),
		"skipped":   prop("boolean", "он сказал, что эту группу пропустил"),
		"exercises": listOf(exercise, "упражнения, если назвал"),
	}, "name")
	day := prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»; пусто — сегодня")
	to.Add("log_workout",
		"Записать тренировку по словам Павла и показать ему заполненную форму, где он поправит остальное кнопками. Передавай только то, что он сказал, группы — в том порядке, в каком делал.",
		obj(map[string]any{
			"date": day, "started": prop("string", "начало HH:MM, если назвал"), "ended": prop("string", "конец HH:MM, если назвал"),
			"as_planned": prop("boolean", "всё сделано по программе"), "not_done": prop("boolean", "тренировки не было"),
			"groups": listOf(group, "что сделал, по порядку"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in workoutArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if !in.AsPlanned && !in.NotDone && len(in.Groups) == 0 {
				return "", fmt.Errorf("нечего записывать: нужны groups, as_planned или not_done; спросить подробности — ask_workout")
			}
			return s.report(ctx, in, false)
		})
	to.Add("ask_workout",
		"Показать форму тренировки с группами по программе, чтобы Павел отметил кнопками группы, упражнения, подходы и веса. Когда он сказал, что позанимался, но без подробностей, хочет поправить запись или нужно узнать, что он делал в любой день: вместо вопроса текстом.",
		obj(map[string]any{"date": day}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in workoutArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if err := s.ask(ctx, "ask_workout", workoutQuestion(in.Date, s.today())); err != nil {
				return "", err
			}
			return s.report(ctx, in, true)
		})
}

func choiceQuestion(in models.ChoiceRequest) string {
	pick := "Павел выберет один кнопкой"
	if in.Multiple {
		pick = "Павел может отметить кнопками несколько"
	}
	return in.Question + " Варианты: " + strings.Join(in.Options, "; ") + ". " + pick + "."
}

func workoutQuestion(date string, now time.Time) string {
	const ask = "Павел отметит в ней группы мышц, подходы и веса, и тренировка запишется"
	day, err := parsePastDay(date, now)
	if err != nil || day == "" {
		return "форма записи тренировки: " + ask
	}
	return "форма записи тренировки за " + dayWords(day) + ": " + ask
}

type mealItemArgs struct {
	Name      string   `json:"name"`
	English   string   `json:"english"`
	Amount    string   `json:"amount"`
	Brand     string   `json:"brand"`
	BrandSaid string   `json:"brand_said"`
	Cafe      bool     `json:"cafe"`
	Addition  bool     `json:"addition"`
	Group     string   `json:"group"`
	State     string   `json:"state"`
	Flags     []string `json:"flags"`
}

type mealArgs struct {
	Meal  string         `json:"meal"`
	Title string         `json:"title"`
	Kind  string         `json:"kind"`
	Date  string         `json:"date"`
	Time  string         `json:"time"`
	Note  string         `json:"note"`
	Photo int            `json:"photo"`
	Items []mealItemArgs `json:"items"`
}

const (
	mealToldAhead = time.Hour
	answeredLate  = 10 * time.Minute
	isoDay        = "2006-01-02"
	monthsTold    = 6
	wholeDay      = "day"
	answerRule    = "Павлу уже показана карточка: в ней день, все строки с числами и итог дня, не повторяй их. Если он только рассказал, что ел, скажи одной-двумя фразами то, чего в карточке нет: у каких строк вес оценён (в rows у них «вес оценён»), а какие посчитаны по его числам; об удачном поиске не отчитывайся. Если он поправил или пожаловался, скажи по строкам из answer, что было, что стало и почему. Если он о чём-то спросил или сказал, как отвечать, ответь на это и так, как он велел. rows — строки записи и откуда каждое число: объясняй по ним, своих чисел и причин не добавляй. brands_not_found — у этих марок страница не нашлась: скажи прямо. doubts — что осталось сомнительным: тоже скажи. day — остальные записи того же дня и итог всего дня: просит весь список или итог за день — перечисли строки всех записей и назови этот итог, сам не складывай."
	itemStates    = "raw dry boiled steamed stewed fried deep_fried baked grilled canned cured"
)

func groupIDs() []string {
	tables, err := portion.DefaultTables()
	if err != nil {
		return nil
	}
	ids := tables.GroupIDs()
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}
	return out
}

func (s FormScope) token(args json.RawMessage) string {
	if s.RunID == nil {
		return ""
	}
	sum := sha1.Sum(append([]byte(s.RunID.String()+":"), args...))
	return hex.EncodeToString(sum[:])
}

func (s FormScope) openMeal(ctx context.Context, in models.FormOpening, gaps, doubts []string) (string, error) {
	in.RunID = s.RunID
	card, err := s.Core.OpenForm(ctx, s.ChatID, s.Channel, in)
	if err != nil {
		return "", err
	}
	s.Desk.put(card.Text)
	if card.Answer == "" {
		return fmt.Sprintf(formShown, card.Text), nil
	}
	out := map[string]any{"answer": card.Answer, "card": card.Text, "rule": answerRule}
	if open := s.opened(ctx, ""); len(open.Lines) > 0 {
		out["rows"] = LinesText(open.Lines)
		if beside := BesideText(open.Lines, open.Beside); beside != "" {
			out["day"] = beside
		}
	}
	if in.Meal != nil {
		if found := labelsOf(in.Meal.Items); len(found) > 0 {
			out["brands"] = found
		}
	}
	if len(gaps) > 0 {
		out["brands_not_found"] = gaps
	}
	if len(doubts) > 0 {
		out["doubts"] = doubts
	}
	return answerJSON(out)
}

func labelsOf(items []models.MealItem) []string {
	var out []string
	for _, it := range items {
		l := it.Label
		if l.Source == "" {
			continue
		}
		line := it.Name + ": " + l.Title
		if l.Pack > 0 {
			line += fmt.Sprintf(", упаковка %s г", fmt.Sprint(l.Pack))
		}
		if l.Piece > 0 {
			line += fmt.Sprintf(", штука %s г", fmt.Sprint(l.Piece))
		}
		if l.Pieces > 1 {
			line += fmt.Sprintf(", %s шт в упаковке", fmt.Sprint(l.Pieces))
		}
		out = append(out, line+", источник "+l.Source)
	}
	return out
}

func (s FormScope) block(number int) (foodphoto.Block, error) {
	shelf := s.Shelf
	if shelf == nil {
		shelf = foodphoto.Photos
	}
	if s.RunID == nil {
		return foodphoto.Block{}, fmt.Errorf("блока фото %d нет: разбор фото привязан к сообщению. Запиши еду по словам Павла без photo", number)
	}
	return shelf.Find(s.RunID.String(), number)
}

func answerJSON(body map[string]any) (string, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("ответ инструмента: %w", err)
	}
	return string(raw), nil
}

func macrosLine(m models.Macros) string {
	if m == (models.Macros{Kcal: m.Kcal}) {
		return fmt.Sprintf("%.0f ккал", m.Kcal)
	}
	return fmt.Sprintf("%.0f ккал · Б %.0f · Ж %.0f · У %.0f", m.Kcal, m.Protein, m.Fat, m.Carbs)
}

func rowsText(rows []models.MealRow) string {
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		grams := fmt.Sprintf("%.0f г", r.Grams)
		if r.Estimated {
			grams = "≈" + grams
		}
		lines = append(lines, fmt.Sprintf("%s — %s — %.0f ккал", r.Name, grams, r.Kcal))
	}
	return strings.Join(lines, "\n")
}

func (s FormScope) addMeal(to *Static) {
	brandArg := prop("string", "официальное название марки, сети или производителя латиницей или как на упаковке, только если Павел её назвал; у обычной еды пусто")
	brandSaidArg := prop("string", "эта марка так, как её написал Павел")
	item := obj(map[string]any{
		"name":       prop("string", "что это и как приготовлено, словами Павла, полностью и не переименовывая: «протеин» — это «протеин», а не «протеиновый коктейль»; «пирожок с капустой печёный», «чизкейк с ягодным соусом»; если еда названа маркой («Сникерс», «Активиа»), его слово и есть название"),
		"english":    prop("string", "то же коротко по-английски для поиска витаминов в таблице продуктов: «rice, cooked», «meat patty with tomato sauce»"),
		"amount":     prop("string", "всё, что он сказал о количестве и размере этой еды, дословно и целиком, со всеми числами: «250мл», «2 маленьких», «размером с ладонь», «чуть-чуть», «упаковка 90г, половина», «1/4 от пачки», «30 белка», «как вчера»; не сказал — пустая строка"),
		"brand":      brandArg,
		"brand_said": brandSaidArg,
		"cafe":       prop("boolean", "true, если он сказал, что эта еда из кофейни, кафе, ресторана, пекарни или фастфуда"),
		"addition":   prop("boolean", "true, если это посыпка или добавка внутри другого блюда: мёд в твороге, тёртый сыр на супе, ягоды сверху"),
		"group":      prop("string", "группа продукта, одно из: "+strings.Join(groupIDs(), ", ")),
		"state":      prop("string", "как приготовлено, одно из: "+strings.Join(strings.Fields(itemStates), ", ")),
		"flags":      listOf(prop("string", ""), "слова Павла о составе как он их сказал: пп, диетический, без масла, без сахара, во фритюре, жирный"),
	}, "name", "english", "amount", "group")
	to.Add("log_meal",
		"Записать еду и показать Павлу таблицу по продуктам с калориями, БЖУ и клетчаткой; витамины и минералы посчитаются сами. Каждый продукт отдельной строкой. Ты раскладываешь его слова на строки, а вес и состав каждой строки оценивает нутрициолог внутри инструмента: он видит все сообщения Павла, страницы марок и прежние записи. Своих чисел не передавай. Фото из сообщения прикрепится само. Если фото разобрано и в сообщении есть блок, передай его номер в photo: продукты и веса возьмутся из блока, items тогда только для нового продукта или когда Павел сам назвал вес или количество. До записи список сверяется со словами Павла: вернулась ошибка с расхождениями — исправь названные строки.",
		obj(map[string]any{
			"photo": prop("integer", "номер блока из разбора фото («Запиши: вызови log_meal с photo=1»); items блока переписывать не надо"),
			"items": listOf(item, "всё съеденное по продуктам, передаётся сразу первым же вызовом; с photo — только новый продукт или слова Павла о весе и количестве, если их нет — пустой список"),
			"title": prop("string", "короткое название: «Гречка с курицей»"),
			"kind":  enumProp([]string{"breakfast", "lunch", "dinner", "snack", wholeDay}, "приём пищи; day — в сообщении еда за весь день; пусто — по времени"),
			"date":  prop("string", "день, за который эта еда: YYYY-MM-DD, «сегодня», «вчера»; пусто — сегодня"),
			"time":  prop("string", "когда ел, HH:MM, только если он назвал время"),
			"meal":  prop("string", "номер записи, если исправляешь уже записанную еду"),
			"note":  prop("string", "одна фраза Павлу под таблицей, только если она полезна"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in mealArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if len(in.Items) == 0 && in.Meal == "" && in.Photo == 0 {
				return "", fmt.Errorf("нужны items или photo; карточки частых блюд показывает show_dishes")
			}
			var block foodphoto.Block
			if in.Photo != 0 {
				var err error
				if block, err = s.block(in.Photo); err != nil {
					return "", err
				}
			}
			out := models.MealReport{Title: in.Title, Kind: in.Kind, Note: in.Note, Token: s.token(args)}
			if in.Kind == wholeDay {
				out.Kind, out.WholeDay = "", true
			}
			var err error
			if out.At, err = s.mealMoment(in.Date, in.Time); err != nil {
				return "", fmt.Errorf("time: %w", err)
			}
			if out.Date, err = s.day(in.Date); err != nil {
				return "", fmt.Errorf("date: %w", err)
			}
			if out.Record, err = s.record(ctx, tasksclient.RecordMeal, in.Meal); err != nil {
				return "", err
			}
			if len(s.Photos) > 0 {
				out.Photo = s.Photos[0]
			}
			var missed []unfound
			if out.Items, missed, err = s.eaten(ctx, in.Items); err != nil {
				return "", err
			}
			if in.Photo != 0 {
				out.Items = block.Merge(out.Items)
			}
			if err := s.keepsRecorded(ctx, out.Record, out.Items); err != nil {
				return "", err
			}
			doubts, absent, err := s.weighed(ctx, &out)
			if err != nil {
				return "", err
			}
			missed = slices.DeleteFunc(append(missed, absent...), func(m unfound) bool {
				return !slices.ContainsFunc(out.Items, func(it models.MealItem) bool { return it.Name == m.name })
			})
			return s.openMeal(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &out}, unfoundWords(missed, sourcedItems(out.Items)), doubts)
		})
	to.Add("revise_meal",
		"Изменить записанную еду, когда Павел о ней высказался: поправил, пояснил, сравнил с другой едой, пожаловался на числа, подтвердил, назвал общую калорийность. Нутрициолог внутри инструмента прочитает его слова целиком и оценит названные строки заново. Не спрашивай и не торгуйся: вызови и скажи, что изменилось. Без meal берётся последняя записанная еда.",
		obj(map[string]any{
			"meal":       prop("string", "номер записи; пусто — последняя записанная еда"),
			"verdict":    enumProp([]string{verdictWrong, makeLess, makeMore, forms.VerdictRight}, "обо всей записи: wrong — числа неверны, но не сказано, в какую сторону («бред», «у половины позиций»); make_less — числа надо уменьшить: завышено, слишком много, съел меньше; make_more — числа надо увеличить: занижено, слишком мало, съел больше; right — теперь верно. Говорит только об отдельной еде — оставь пустым"),
			"total_kcal": prop("number", "если Павел сам назвал общий итог в ккал"),
			"items": listOf(obj(map[string]any{
				"name":       prop("string", "продукт из таблицы"),
				"verdict":    enumProp([]string{verdictWrong, makeLess, makeMore, forms.VerdictRight}, "что сделать с числом этой еды: make_less — уменьшить (завышено, слишком много, столько не было); make_more — увеличить (занижено, слишком мало, было больше); wrong — неверно без направления или сравнил с другой едой; right — верно"),
				"amount":     prop("string", "его слова о количестве именно этой еды, если записано не так, как он сказал, или он сказал новое: «30 белка», «0.5», «объём как два яблока»; дословно"),
				"grams":      prop("number", "вес, только если Павел сам назвал граммы"),
				"brand":      brandArg,
				"brand_said": brandSaidArg,
				"remove":     prop("boolean", "true — этой еды не было или она записана дважды, убрать строку; убраны все строки — запись удалится целиком"),
			}, "name"), "только еда, о которой он говорит; остальные строки не изменятся"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in reviseArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			done, gaps, err := s.revise(ctx, in.plain())
			if err != nil {
				return "", err
			}
			if done.Card != "" {
				s.Desk.put(done.Card)
			}
			out := map[string]any{"answer": done.Answer, "before": macrosLine(done.Before), "after": macrosLine(done.After), "table": rowsText(done.Rows), "rule": answerRule}
			open := s.opened(ctx, done.Record)
			if len(open.Lines) > 0 {
				out["rows"] = LinesText(open.Lines)
				delete(out, "table")
			}
			if beside := BesideText(open.Lines, done.Beside); beside != "" {
				out["day"] = beside
			}
			if len(gaps) > 0 {
				out["brands_not_found"] = gaps
			}
			return answerJSON(out)
		})
	to.Add("show_dishes",
		"Показать карточки частых блюд: Павел нажимает блюдо, и оно записано. Когда он хочет записать еду, но не сказал какую.",
		obj(map[string]any{
			"date": prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»"),
			"time": prop("string", "когда ел, HH:MM; пусто — сейчас"),
		}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in mealArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			at, err := s.mealMoment(in.Date, in.Time)
			if err != nil {
				return "", fmt.Errorf("time: %w", err)
			}
			day, err := s.day(in.Date)
			if err != nil {
				return "", fmt.Errorf("date: %w", err)
			}
			if err := s.ask(ctx, "show_dishes", "карточки частых блюд: Павел выберет, что ел, и еда запишется"); err != nil {
				return "", err
			}
			return s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{At: at, Date: day}})
		})
}

func (s FormScope) record(ctx context.Context, kind, ref string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", nil
	}
	r, err := findRecord(ctx, tasksclient.New(s.Tasks), kind, ref, s.Now())
	return r.ID, err
}

func findRecord(ctx context.Context, tasks *tasksclient.Client, kind, ref string, now time.Time) (tasksclient.Record, error) {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#№"))
	if len(ref) < 4 {
		return tasksclient.Record{}, fmt.Errorf("номер записи слишком короткий: %q", ref)
	}
	records, err := tasks.Records(ctx, kind, "2000-01-01", now.AddDate(1, 0, 0).Format("2006-01-02"))
	if err != nil {
		return tasksclient.Record{}, err
	}
	for _, r := range records {
		if strings.HasPrefix(r.ID, ref) {
			return r, nil
		}
	}
	return tasksclient.Record{}, fmt.Errorf("записи #%s нет", ref)
}
