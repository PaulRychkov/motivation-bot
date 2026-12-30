package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/printed"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	wholeDay      = "day"
	sameFoodShare = 0.7
	cardShown     = "Карточку со всеми строками, граммами, БЖУ и итогом дня Павел уже видит в чате: не перечисляй их снова. В ответе — только то, чего в карточке нет: ответ на его вопрос, что ты решил за него (непонятное слово, порция, день), что с числом не так. Добавить нечего — ответь одним словом «готово»: карточки достаточно, и это слово ему не уйдёт."
	cardSeen      = "Карточка с этими строками и итогом дня показана Павлу."
)

type nutrition struct {
	Kcal    float64 `json:"kcal"`
	Protein float64 `json:"protein"`
	Fat     float64 `json:"fat"`
	Carbs   float64 `json:"carbs"`
	Fiber   float64 `json:"fiber"`
	Alcohol float64 `json:"alcohol"`
}

type foodArgs struct {
	Name    string    `json:"name"`
	English string    `json:"english"`
	Amount  string    `json:"amount"`
	Grams   float64   `json:"grams"`
	Kcal    float64   `json:"kcal"`
	Protein float64   `json:"protein"`
	Fat     float64   `json:"fat"`
	Carbs   float64   `json:"carbs"`
	Per100  nutrition `json:"per_100"`
	From    string    `json:"from"`
	Brand   string    `json:"brand"`
	Cafe    bool      `json:"cafe"`
	Search  bool      `json:"search"`
}

type mealArgs struct {
	Date  string     `json:"date"`
	From  string     `json:"day_from"`
	Time  string     `json:"time"`
	Kind  string     `json:"kind"`
	Title string     `json:"title"`
	Photo string     `json:"photo"`
	Again bool       `json:"again"`
	Items []foodArgs `json:"items"`
}

func foodProps() map[string]any {
	return map[string]any{
		"name":    prop("string", "что это, его словами: «рис отварной», «пирожок с капустой печёный». Воду, молоко, соус, другие добавки и способ готовки, которых нет в его словах и на фото, не дописывай. Гарнир, мясо и соус с одной тарелки и всё, что он соединил плюсом, — отдельные строки; суп, салат, пирог — одна"),
		"english": prop("string", "то же по-английски, коротко: для поиска витаминов в таблице продуктов"),
		"amount":  prop("string", "его слова о количестве этой еды, дословно: «2 маленьких», «половина пачки»; не говорил — пусто"),
		"grams":   prop("number", "вес порции в граммах (у напитка мл), только если он известен: Павел назвал его, он напечатан на съеденной упаковке или прямо считается из его слов и упаковки («1/6 от 380 г» — 63). Прикидка на глаз сюда не идёт, оставь пустым: порцию оценит инструмент"),
		"kcal":    prop("number", "калории всей этой порции, только если Павел сам их назвал. Число относится к той еде, при которой стоит: в «салат 200 ккал + хлеб» 200 — у салата, а хлеб — отдельная строка без числа"),
		"protein": prop("number", "граммы белка в порции, только если Павел сам их назвал: так и запишутся"),
		"fat":     prop("number", "то же для жиров"),
		"carbs":   prop("number", "то же для углеводов"),
		"per_100": obj(map[string]any{
			"kcal": prop("number", ""), "protein": prop("number", ""), "fat": prop("number", ""), "carbs": prop("number", ""), "fiber": prop("number", ""),
			"alcohol": prop("number", "спирт на 100 г: крепость × 0,79; только у спиртного"),
		}),
		"from":   prop("string", "откуда grams, kcal и per_100: «сказал сам», «этикетка на фото», адрес страницы. Без чисел — пусто"),
		"brand":  prop("string", "марка, сеть или производитель только этой еды, если он её назвал или она видна на фото: тем же словом, что у него. К соседним строкам её не относи. Страница продукта найдётся в интернете"),
		"cafe":   prop("boolean", "еда из кафе, столовой, пекарни, фастфуда"),
		"search": prop("boolean", "он сам просит найти этот продукт в интернете: искать заново, даже если уже искали"),
	}
}

func foodSchema(extra map[string]any, required ...string) map[string]any {
	props := foodProps()
	props["per_100"].(map[string]any)["description"] = "состав на 100 г с этикетки или страницы этого самого продукта; не помнишь источник — не передавай"
	for name, p := range extra {
		props[name] = p
	}
	return obj(props, required...)
}

func NewMealTools(s Scope) *Static {
	to := NewStatic()
	s.addLogMeal(to)
	s.addEditMeal(to)
	s.addDishes(to)
	return to
}

func (s Scope) addLogMeal(to *Static) {
	to.Add("log_meal",
		"Записать еду, которую съел Павел. Одна запись — один приём пищи или весь день. Каждая еда — отдельная строка, ничего из сказанного не пропускай и не добавляй. Известные числа (он назвал, этикетка, страница) передай точно; остальное инструмент сам найдёт в интернете, в прежних записях и оценит, вернёт строки с номерами, итог дня и остаток до цели. Меняешь уже записанное — edit_meal.",
		obj(map[string]any{
			"items":    listOf(foodSchema(nil, "name"), "вся еда этой записи"),
			"date":     prop("string", "день, за который эта еда: YYYY-MM-DD, «сегодня», «вчера»; пусто — сегодня"),
			"day_from": prop("string", dayFromAbout),
			"time":     prop("string", "когда ел, HH:MM, только если он назвал время"),
			"kind":     enumProp([]string{"breakfast", "lunch", "dinner", "snack", wholeDay}, "приём пищи; day — рассказал сразу за весь день; пусто — по времени"),
			"title":    prop("string", "короткое название: «Гречка с курицей»"),
			"photo":    prop("string", "номер фото этой еды из метки сообщения, если оно есть"),
			"again":    prop("boolean", "true, если такая же еда за этот день уже записана и это ещё одна порция"),
		}, "items"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in mealArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if len(in.Items) == 0 {
				return "", errors.New("нет ни одной еды в items")
			}
			return s.logMeal(ctx, in, s.token("log_meal", args))
		})
}

func (s Scope) sourced(ctx context.Context, foods []foodArgs) error {
	if s.Page == nil {
		return nil
	}
	for _, food := range foods {
		address := sourcePage(food.From)
		if address == "" || food.Per100.Kcal <= 0 {
			continue
		}
		_, text, err := s.Page(ctx, address)
		if err != nil {
			s.logger().Info("страница состава не открылась", zap.String("source", address), zap.Error(err))
			return fmt.Errorf(unseenPage, food.Name, address)
		}
		if holds, readable := printed.HoldsEnergy(text, food.Per100.Kcal); readable && !holds {
			return fmt.Errorf("%s: на странице %s нет %.0f ккал на 100 г. Открой её через open_page и передай число с неё, а если оно о другом продукте, вызови без per_100 и from", food.Name, address, food.Per100.Kcal)
		}
	}
	return nil
}

func (s Scope) logMeal(ctx context.Context, in mealArgs, token string) (string, error) {
	report := models.MealReport{Title: in.Title, Kind: in.Kind, Token: token, Photo: s.photo(in.Photo)}
	if in.Kind == wholeDay {
		report.Kind, report.WholeDay = "", true
	}
	var err error
	if report.At, err = s.mealMoment(in.Date, in.Time); err != nil {
		return "", fmt.Errorf("time: %w", err)
	}
	if report.Date, err = s.day(in.Date); err != nil {
		return "", fmt.Errorf("date: %w", err)
	}
	if err = s.talkedDay(report.Date, in.From); err != nil {
		return "", err
	}
	rows := make([]foodRow, len(in.Items))
	for i, it := range in.Items {
		if rows[i], err = s.newRow(it); err != nil {
			return "", err
		}
		report.Items = append(report.Items, rows[i].item)
	}
	if err := s.sourced(ctx, in.Items); err != nil {
		return "", err
	}
	draft, err := s.draft(ctx, &report)
	if err != nil {
		return "", err
	}
	if s.dropUnsaid(rows, report.Items, draft.Lines) {
		if draft, err = s.draft(ctx, &report); err != nil {
			return "", err
		}
	}
	if same, found := repeated(report.Items, draft.Beside); found && !in.Again {
		return "", fmt.Errorf("такая еда за %s уже записана: %s\nПоправить её — edit_meal с meal=%s. Если это ещё одна порция, вызови log_meal с again=true", draft.Date, mealText(same), same.Number)
	}
	for i := range rows {
		rows[i].known = draft.Lines[i].Known
	}
	notes, err := s.measure(ctx, rows, "")
	if err != nil {
		return "", err
	}
	for i := range rows {
		report.Items[i] = rows[i].item
	}
	card, err := s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &report})
	if err != nil {
		return "", err
	}
	s.Undo.created(card.Record)
	return s.mealSaved(ctx, card.Record, "Записано", nil, notes)
}

func (s Scope) dropUnsaid(rows []foodRow, items []models.MealItem, lines []models.MealLine) (dropped bool) {
	said := s.toldAbout()
	for i := range rows {
		name := portion.WithoutUnsaid(items[i].Name, said)
		if lines[i].Known != nil || name == items[i].Name {
			continue
		}
		rows[i].item.Name, items[i].Name, dropped = name, name, true
	}
	return dropped
}

func (s Scope) photo(ref string) string {
	ref = strings.ToLower(strings.Trim(strings.TrimSpace(ref), "#№"))
	for _, id := range s.Attached {
		if ref != "" && strings.HasPrefix(id, ref) {
			return id
		}
	}
	return ""
}

func (s Scope) draft(ctx context.Context, in *models.MealReport) (models.MealDraft, error) {
	draft, err := s.Core.DraftMeal(ctx, s.ChatID, models.FormOpening{Kind: forms.KindMeal, RunID: s.RunID, Meal: in})
	if err != nil {
		return draft, err
	}
	if len(draft.Lines) != len(in.Items) {
		return draft, errors.New("черновик записи не совпал со списком еды")
	}
	return draft, nil
}

func (s Scope) acquaint(ctx context.Context, record string, rows []foodRow) error {
	if len(rows) == 0 {
		return nil
	}
	report := models.MealReport{Record: record}
	for _, r := range rows {
		report.Items = append(report.Items, r.item)
	}
	draft, err := s.draft(ctx, &report)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].known = draft.Lines[i].Known
	}
	return nil
}

func repeated(items []models.MealItem, beside []models.DayMeal) (models.DayMeal, bool) {
	for _, meal := range beside {
		names, same := lineNames(meal.Lines), 0
		for _, it := range items {
			if _, found := portion.Named(names, it.Name); found {
				same++
			}
		}
		if share := float64(same); share >= sameFoodShare*float64(len(items)) && share >= sameFoodShare*float64(len(meal.Lines)) {
			return meal, true
		}
	}
	return models.DayMeal{}, false
}

func lineNames(lines []models.MealLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Name
	}
	return out
}

func (s Scope) mealSaved(ctx context.Context, record, what string, was []models.MealLine, notes []string) (string, error) {
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID, record)
	if err != nil || !found {
		return "", fmt.Errorf("запись сделана, но не прочиталась: %w", errors.Join(err, errors.New("проверь её через meals_of_day")))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: запись #%s за %s «%s».\n", what, open.Number, dayWords(open.Date), open.Title)
	if was != nil {
		b.WriteString(changesText(was, open.Lines))
	}
	b.WriteString(LinesText(open.Lines))
	b.WriteString(BesideText(open.Lines, open.Beside))
	if left := s.leftOf(ctx, open); left != "" {
		b.WriteString(left + "\n")
	}
	for _, note := range notes {
		b.WriteString(note + "\n")
	}
	b.WriteString(cardShown)
	return b.String(), nil
}

func ShowsCard(output string) bool { return strings.HasSuffix(output, cardShown) }

func CardSeen(output string) string {
	if !ShowsCard(output) {
		return output
	}
	return strings.TrimSuffix(output, cardShown) + cardSeen
}

func (s Scope) leftOf(ctx context.Context, open models.OpenEstimate) string {
	eaten := totalOf(open.Lines)
	for _, m := range open.Beside {
		eaten.Kcal += totalOf(m.Lines).Kcal
	}
	w := NewWellness(s.Tasks, s.Now, s.today)
	return w.dayGoal(ctx, open.Date, eaten.Kcal)
}

func changesText(was, now []models.MealLine) string {
	var b strings.Builder
	before, after := totalOf(was), totalOf(now)
	fmt.Fprintf(&b, "Было %.0f ккал, стало %.0f ккал.\n", before.Kcal, after.Kcal)
	names := lineNames(was)
	for _, l := range now {
		at, found := portion.Named(names, l.Name)
		switch {
		case !found:
			fmt.Fprintf(&b, "Новая строка: %s, %.0f г, %.0f ккал.\n", l.Name, l.Grams, l.Kcal)
		case !sameFigures(was[at], l):
			fmt.Fprintf(&b, "%s: было %.0f г и %.0f ккал, стало %.0f г и %.0f ккал.\n", l.Name, was[at].Grams, was[at].Kcal, l.Grams, l.Kcal)
		}
	}
	left := lineNames(now)
	for _, l := range was {
		if _, found := portion.Named(left, l.Name); !found {
			fmt.Fprintf(&b, "Убрано: %s, %.0f ккал.\n", l.Name, l.Kcal)
		}
	}
	return b.String()
}

func sameFigures(a, b models.MealLine) bool {
	return fmt.Sprintf("%.0f %.0f", a.Grams, a.Kcal) == fmt.Sprintf("%.0f %.0f", b.Grams, b.Kcal)
}

func (s Scope) addDishes(to *Static) {
	to.Add("show_dishes",
		"Показать карточки частых блюд: Павел нажимает блюдо, и оно записано. Только когда он хочет записать еду и просит показать, из чего выбрать.",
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
			card, err := s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{At: at, Date: day}})
			if err != nil {
				return "", err
			}
			return "Карточки показаны Павлу:\n" + card.Text, nil
		})
}

func (s Scope) opened(ctx context.Context, ref string) (models.OpenEstimate, error) {
	record := ""
	if strings.TrimSpace(ref) != "" {
		kept, err := s.record(ctx, tasksclient.RecordMeal, ref)
		if err != nil {
			return models.OpenEstimate{}, err
		}
		record = kept.ID
	}
	open, found, err := s.Core.OpenEstimate(ctx, s.ChatID, record)
	if err != nil {
		return open, fmt.Errorf("запись о еде не прочиталась: %w", err)
	}
	if found {
		return open, nil
	}
	if record == "" {
		return open, errors.New("за последние сутки еда не записана: назови номер записи в meal, номера показывает meals_of_day")
	}
	kept, err := s.records().Record(ctx, tasksclient.RecordMeal, record)
	if err != nil {
		return open, err
	}
	meal, err := models.DayMealOf(kept)
	if err != nil {
		return open, err
	}
	out := models.OpenEstimate{Record: meal.Record, Number: meal.Number, Date: kept.Date, Title: meal.Title, Lines: slices.Clone(meal.Lines)}
	if meal.At != nil {
		out.RecordedAt = *meal.At
	}
	return out, nil
}
