package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/core/forms"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/tasksclient"
)

const formShown = "Форма уже показана Павлу, он видит её целиком:\n%s\nЕсли все его просьбы выполнены и добавить нечего — ответь одним словом ГОТОВО. Не пересказывай форму."

type Desk struct {
	mu    sync.Mutex
	shown []string
	asked bool
}

func (d *Desk) Shown() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.shown) > 0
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

func (d *Desk) claimQuestion() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.asked {
		return fmt.Errorf("вопрос с кнопками в этом ответе уже есть, второй сразу задавать нельзя")
	}
	d.asked = true
	return nil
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
	Desk    *Desk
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

func (s FormScope) moment(date, clock string) (*time.Time, error) {
	if strings.TrimSpace(clock) == "" {
		return nil, nil
	}
	now := s.Now()
	day, err := parsePastDay(date, now)
	if err != nil {
		return nil, err
	}
	midnight, err := time.ParseInLocation("2006-01-02", day, now.Location())
	if err != nil {
		return nil, err
	}
	at, err := momentOn(clock, midnight, midnight)
	if err != nil {
		return nil, err
	}
	return &at, nil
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
	scope.addChoice(s)
	scope.addWorkout(s)
	scope.addMeal(s)
	return s
}

func (s FormScope) addChoice(to *Static) {
	to.Add("ask_choice",
		"Спросить Павла кнопками: вопрос и от 2 до 12 вариантов, multiple=true — можно отметить несколько. Только когда без его ответа правда нельзя: данных нет нигде и решить сам ты не можешь.",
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
			if err := s.Desk.claimQuestion(); err != nil {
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
	if strings.TrimSpace(in.Date) != "" {
		if out.Date, err = parsePastDay(in.Date, s.Now()); err != nil {
			return "", err
		}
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
		"Показать форму тренировки с группами по программе, чтобы Павел отметил кнопками группы, упражнения, подходы и веса. Когда он сказал, что позанимался, но без подробностей, или хочет поправить запись.",
		obj(map[string]any{"date": day}),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in workoutArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			return s.report(ctx, in, true)
		})
}

type mealArgs struct {
	Meal  string `json:"meal"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Date  string `json:"date"`
	Time  string `json:"time"`
	Note  string `json:"note"`
	Items []struct {
		Name    string  `json:"name"`
		Grams   float64 `json:"grams"`
		Food    string  `json:"food"`
		Kcal    float64 `json:"kcal"`
		Protein float64 `json:"protein"`
		Fat     float64 `json:"fat"`
		Carbs   float64 `json:"carbs"`
		Fiber   float64 `json:"fiber"`
	} `json:"items"`
}

func (s FormScope) addMeal(to *Static) {
	item := obj(map[string]any{
		"name":    prop("string", "продукт или блюдо по-русски, с тем, как приготовлено: «гречка варёная»"),
		"grams":   prop("number", "вес порции в граммах; не назван — оцени по обычной порции"),
		"food":    prop("string", "id или точное название из food_search, если искал"),
		"kcal":    prop("number", "твоя оценка на 100 г"),
		"protein": prop("number", "на 100 г"),
		"fat":     prop("number", "на 100 г"),
		"carbs":   prop("number", "на 100 г"),
		"fiber":   prop("number", "на 100 г"),
	}, "name", "grams", "kcal", "protein", "fat", "carbs")
	to.Add("log_meal",
		"Записать еду и показать Павлу таблицу по продуктам с калориями, БЖУ и клетчаткой; витамины, минералы и флавоноиды посчитаются сами. Каждый продукт отдельной строкой, масло, соус, сахар и напитки тоже. Фото из сообщения прикрепится само.",
		obj(map[string]any{
			"items": listOf(item, "всё съеденное по продуктам"),
			"title": prop("string", "короткое название: «Гречка с курицей»"),
			"kind":  enumProp([]string{"breakfast", "lunch", "dinner", "snack"}, "приём пищи; пусто — по времени"),
			"date":  prop("string", "день: YYYY-MM-DD, «сегодня», «вчера»"),
			"time":  prop("string", "когда ел, HH:MM; пусто — сейчас"),
			"meal":  prop("string", "номер записи, если исправляешь уже записанную еду"),
			"note":  prop("string", "одна фраза Павлу под таблицей, только если она полезна"),
		}, "items"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in mealArgs
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if len(in.Items) == 0 && in.Meal == "" {
				return "", fmt.Errorf("нужны items; карточки частых блюд показывает show_dishes")
			}
			out := models.MealReport{Title: in.Title, Kind: in.Kind, Note: in.Note}
			var err error
			if out.At, err = s.moment(in.Date, in.Time); err != nil {
				return "", fmt.Errorf("time: %w", err)
			}
			if out.Record, err = s.record(ctx, tasksclient.RecordMeal, in.Meal); err != nil {
				return "", err
			}
			if len(s.Photos) > 0 {
				out.Photo = s.Photos[0]
			}
			for _, it := range in.Items {
				food := models.MealItem{Name: it.Name, Grams: it.Grams, Food: it.Food}
				if it.Kcal > 0 {
					food.Per100 = map[string]float64{"kcal": it.Kcal, "protein": it.Protein, "fat": it.Fat, "carbs": it.Carbs, "fiber": it.Fiber}
				}
				out.Items = append(out.Items, food)
			}
			return s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &out})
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
			at, err := s.moment(in.Date, in.Time)
			if err != nil {
				return "", fmt.Errorf("time: %w", err)
			}
			return s.open(ctx, models.FormOpening{Kind: forms.KindMeal, Meal: &models.MealReport{At: at}})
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
