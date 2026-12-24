package gate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	PurposeJudge = "Проверяю, выполнена ли просьба"

	effectShown = 8000
	readShown   = 500
	readsShown  = 6
	cardShown   = 1500
	saidShown   = 6

	emptyReply   = "Ответа нет: ни текста, ни карточки."
	wordlessFood = "К таблице еды нужен ответ словами: что записано или что изменилось, итог, где взята обычная порция вместо его слов, какие марки не нашлись в интернете."
	notDone      = "Просьба Павла не выполнена."
	onlyAsksBack = "Ответ только просит Павла самого назвать ошибку или подтвердить данные. Ответь по существу: что он сказал и что записано."
	spoiled      = "Запись о еде расходится с его словами, исправь её через revise_meal и отвечай уже по новой записи: "
	pressesMost  = 2
	fulfilled    = "просьба Павла выполнена"
	nothingDone  = "Инструменты ничего не меняли."
)

var foodTools = map[string]bool{"log_meal": true, "revise_meal": true}

func AboutFood(tool string) bool { return foodTools[tool] }

func (w Work) touchedFood() bool {
	return slices.ContainsFunc(w.Effects, func(e models.OrderEffect) bool { return AboutFood(e.Tool) })
}

type Failure struct {
	Tool  string
	Title string
	Why   string
}

type Work struct {
	Effects []models.OrderEffect
	Reads   []string
	Failed  []Failure
	Shown   []string
	Asking  bool
}

func (w Work) triedFood() bool {
	return w.touchedFood() || slices.ContainsFunc(w.Failed, func(f Failure) bool { return AboutFood(f.Tool) })
}

type Keeper struct {
	Ask     Ask
	Model   string
	Prompt  string
	Order   models.Order
	Dialog  string
	Earlier string
	Food    string
	Days    string
	Gaps    []string

	pressed int
}

type Ruling struct {
	Permit  *models.Permit
	Text    string
	Reasons []string
	Act     bool
}

func (r Ruling) Passed() bool { return r.Permit != nil }

type verdict struct {
	AboutFood bool    `json:"about_food"`
	AsksBack  phrases `json:"asks_back"`
	Done      bool    `json:"done"`
	Missing   string  `json:"missing"`
}

type phrases []string

func (p *phrases) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*p = phrases{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(p))
}

func (k *Keeper) Rule(ctx context.Context, work Work, draft string) (Ruling, error) {
	draft = strings.TrimSpace(draft)
	if draft == "" && len(work.Shown) == 0 {
		return Ruling{Reasons: []string{emptyReply}}, nil
	}
	if draft == "" && work.touchedFood() {
		return Ruling{Reasons: []string{wordlessFood}}, nil
	}
	got, err := askObject[verdict](ctx, k.Ask, k.Model, PurposeJudge, k.Prompt, k.matter(work, draft))
	if err != nil {
		return Ruling{}, fmt.Errorf("проверка ответа: %w", err)
	}
	if got.AboutFood && len(k.Gaps) > 0 && !work.triedFood() && k.pressed < pressesMost {
		k.pressed++
		return Ruling{Reasons: []string{spoiled + strings.Join(k.Gaps, "; ")}, Act: true}, nil
	}
	if got.Done {
		if !work.Asking {
			for _, phrase := range got.AsksBack {
				draft, _ = transcript.Without(draft, phrase)
			}
			if draft == "" && len(got.AsksBack) > 0 {
				return Ruling{Reasons: []string{onlyAsksBack}}, nil
			}
		}
		proof := models.Proof{Need: fulfilled, Quote: clip(draft, readShown)}
		return Ruling{Text: draft, Permit: &models.Permit{Order: k.Order.ID, Digest: models.TextDigest(draft), Proofs: []models.Proof{proof}}}, nil
	}
	missing := strings.TrimSpace(got.Missing)
	if missing == "" {
		missing = notDone
	}
	return Ruling{Reasons: []string{missing}}, nil
}

func (k *Keeper) matter(work Work, draft string) string {
	var b strings.Builder
	b.WriteString("## Переписка\n" + k.Dialog + "\n")
	if k.Earlier != "" {
		b.WriteString("\n## Найдено инструментами бота раньше в этом разговоре\n" + k.Earlier)
	}
	if k.Food != "" {
		b.WriteString("\n" + strings.TrimSpace(k.Food) + "\n(состояние до этого ответа; что изменилось — в разделе «Сделано инструментами»)\n")
	}
	if len(k.Gaps) > 0 {
		b.WriteString("\n## Запись расходится с его словами\n- " + strings.Join(k.Gaps, "\n- ") + "\n")
	}
	b.WriteString("\n## Новые слова Павла, на которые отвечает бот\n")
	said := k.Order.Said
	if len(said) > saidShown {
		said = said[len(said)-saidShown:]
	}
	b.WriteString(strings.TrimSpace(strings.Join(said, "\n")) + "\n")
	if k.Days != "" {
		b.WriteString("(" + k.Days + ")\n")
	}
	b.WriteString("\n## Сделано инструментами после этих слов\n")
	if len(work.Effects) == 0 {
		b.WriteString(nothingDone + "\n")
	}
	for _, e := range work.Effects {
		fmt.Fprintf(&b, "- %s %s: %s\n", e.Tool, clip(e.Input, readShown), clip(e.Output, effectShown))
	}
	if len(work.Reads) > 0 {
		b.WriteString("\n## Прочитано инструментами\n")
		for _, r := range work.Reads[max(0, len(work.Reads)-readsShown):] {
			b.WriteString("- " + clip(r, readShown) + "\n")
		}
	}
	if len(work.Failed) > 0 {
		b.WriteString("\n## Инструменты, которые не сработали\n")
		for _, f := range work.Failed {
			b.WriteString("- " + f.Title + ": " + f.Why + "\n")
		}
	}
	for _, s := range work.Shown {
		b.WriteString("\n## Карточка, которую Павел видит в чате\n" + clip(s, cardShown) + "\n")
	}
	b.WriteString("\n## Ответ бота\n")
	if draft == "" {
		b.WriteString("(только карточка, без текста)\n")
	} else {
		b.WriteString(draft + "\n")
	}
	return b.String()
}

func Note(r Ruling) string {
	return "Ответ не отправлен: он не выполняет просьбу Павла.\n- " + strings.Join(r.Reasons, "\n- ") +
		"\nСделай недостающее, если нужно инструментами, и напиши новый ответ целиком. О проверке Павлу не пиши."
}
