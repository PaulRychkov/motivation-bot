package run

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/agent/appraise"
	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	purposeWords = "Читаю, что он съел"
	purposeFoods = "Сверяю список еды со словами"
	purposeWays  = "Читаю, больше он просит или меньше"
)

const listsFood = "log_meal"

type reading struct {
	once  sync.Once
	ahead sync.WaitGroup
	foods []models.FoodWords

	waysOnce sync.Once
	ways     models.MealWays

	mu    sync.Mutex
	calls map[string]bool
}

func (r *reading) reread(call string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.calls == nil {
		r.calls = map[string]bool{}
	}
	before := r.calls[call]
	r.calls[call] = true
	return before
}

func (t *turn) readAhead(ctx context.Context, step react.Step) {
	if step.Name == skills.OpenTool && t.box.Unlocked(listsFood) {
		t.words.ahead.Go(func() { t.readWords(ctx) })
		t.words.ahead.Go(func() { t.readWays(ctx) })
	}
}

func (t *turn) readWords(ctx context.Context) []models.FoodWords {
	t.words.once.Do(func() {
		foods, err := gate.Reading(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeWords, t.service.Prompts.Get("meal_words"), strings.Join(t.attempt.order.Said, "\n"))
		if err != nil && ctx.Err() == nil {
			t.service.Log.Warn("слова о еде не прочитаны отдельно", zap.Error(err))
		}
		t.words.foods = foods
	})
	return t.words.foods
}

func (t *turn) readWays(ctx context.Context) models.MealWays {
	t.words.waysOnce.Do(func() {
		ways, err := gate.Ways(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeWays, t.service.Prompts.Get("meal_ways"), strings.Join(t.attempt.order.Said, "\n"))
		if err != nil && ctx.Err() == nil {
			t.service.Log.Warn("не прочитано, больше он просит или меньше", zap.Error(err))
		}
		t.words.ways = ways
	})
	return t.words.ways
}

type listing struct {
	mu       sync.Mutex
	verdicts map[string]models.FoodCheck
}

func (l *listing) known(key string) (models.FoodCheck, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	verdict, known := l.verdicts[key]
	return verdict, known
}

func (l *listing) keep(key string, verdict models.FoodCheck) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.verdicts == nil {
		l.verdicts = map[string]models.FoodCheck{}
	}
	l.verdicts[key] = verdict
}

func foodsKey(draft models.MealDraft) string {
	names := make([]string, len(draft.Lines))
	for i, l := range draft.Lines {
		names[i] = markedName(l)
	}
	slices.Sort(names)
	return strings.Join(names, "\n") + besideText(draft.Beside)
}

func besideText(beside []models.DayMeal) string {
	if len(beside) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Еда в других записях этого же дня, она уже записана\n")
	for _, m := range beside {
		fmt.Fprintf(&b, "#%s: %s\n", m.Number, strings.Join(namesOf(m.Lines), "; "))
	}
	return b.String()
}

func markedName(line models.MealLine) string {
	name := line.Name + " [без марки]"
	if line.Brand != "" {
		name = line.Name + " [марка: " + line.Brand + "]"
	}
	if line.Said != "" {
		name += " [его слова о количестве: " + line.Said + "]"
	}
	return name
}

func namesOf(lines []models.MealLine) []string {
	names := make([]string, len(lines))
	for i, l := range lines {
		names[i] = l.Name
	}
	return names
}

func asRead(food models.FoodWords, read []models.FoodWords) models.FoodWords {
	same := func(other models.FoodWords) bool {
		return strings.EqualFold(strings.TrimSpace(other.Words), strings.TrimSpace(food.Words))
	}
	if at := slices.IndexFunc(read, same); at >= 0 {
		return read[at]
	}
	food.Amount = food.Words
	return food
}

func (t *turn) checkList(ctx context.Context, draft models.MealDraft) (models.FoodCheck, error) {
	key := foodsKey(draft)
	if verdict, known := t.listed.known(key); known {
		return verdict, nil
	}
	var b strings.Builder
	foods := t.readWords(ctx)
	if len(foods) > 0 {
		b.WriteString("\n\n## Прочитано без списка\n" + models.FoodWordsText(foods))
	}
	b.WriteString("\n\n## Еда в записи\n")
	for i, line := range draft.Lines {
		fmt.Fprintf(&b, "%d. %s\n", i+1, markedName(line))
	}
	b.WriteString(besideText(draft.Beside))
	list, err := gate.Foods(ctx, t.ask, t.service.Cfg.LLMCheckModel, purposeFoods, t.service.Prompts.Get("meal_list"), t.hisFood()+b.String())
	if err != nil {
		return models.FoodCheck{}, err
	}
	verdict := list.Check(draft.Lines)
	for i, food := range verdict.Missed {
		verdict.Missed[i].FoodWords = asRead(food.FoodWords, foods)
	}
	t.listed.keep(key, verdict)
	return verdict, nil
}

func (t *turn) appraise(ctx context.Context, sheet appraise.Sheet) ([]appraise.Portion, error) {
	appraiser := appraise.Appraiser{Ask: t.ask, Model: t.model, Prompt: t.service.Prompts.Get("appraise"), Log: t.service.Log}
	return appraiser.Appraise(ctx, sheet)
}

func (t *turn) hisFood() string {
	return "## Сообщения Павла, последнее внизу\n" + t.days + "\n" + t.said + "\n\n## На что бот отвечает сейчас\n" + strings.Join(t.attempt.order.Said, "\n")
}

func hisOwn(history []models.DialogMessage) []models.DialogMessage {
	var out []models.DialogMessage
	for _, m := range history {
		if m.Role == models.RoleUser && m.DeletedAt == nil {
			out = append(out, m)
		}
	}
	return out
}
