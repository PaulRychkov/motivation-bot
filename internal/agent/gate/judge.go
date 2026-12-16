package gate

import (
	"context"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	questionNeeded = "needed"
	clarified      = "без ответа Павла задание не выполнить"
)

type metNeed struct {
	ID    int    `json:"id"`
	Met   bool   `json:"met"`
	Quote string `json:"quote"`
	Why   string `json:"why"`
}

type doubt struct {
	ID  int    `json:"id"`
	OK  bool   `json:"ok"`
	Why string `json:"why"`
}

type fault struct {
	Kind  string `json:"kind"`
	Quote string `json:"quote"`
}

type verdict struct {
	Needs    []metNeed `json:"needs"`
	Doubts   []doubt   `json:"doubts"`
	Question string    `json:"question"`
	Faults   []fault   `json:"faults"`
}

var faultWords = map[string]string{
	"refusal":   "отказ вместо результата",
	"argument":  "спор с Павлом",
	"excuse":    "оправдание вместо результата",
	"hand_back": "работа переложена на Павла",
	"off_topic": "не по теме",
	"repeat":    "повтор уже написанного",
}

func (k *Keeper) judge(ctx context.Context, work Work, draft string) (Ruling, error) {
	var doubts []string
	if k.Figures != nil && draft != "" {
		doubts = k.Figures(draft)
	}
	got, err := askObject[verdict](ctx, k.Ask, k.Model, PurposeJudge, k.Prompt, k.matter(work, draft, doubts))
	if err != nil {
		return Ruling{}, fmt.Errorf("приёмка ответа: %w", err)
	}
	weighed := k.weigh(got, work, draft, doubts)
	switch {
	case len(weighed.wrong) > 0:
		return Ruling{Reasons: unique(append(weighed.missing, weighed.wrong...)), Act: weighed.tool != "", Tool: weighed.tool}, nil
	case len(weighed.missing) == 0:
		return k.pass(draft, weighed.proofs), nil
	case got.Question == questionNeeded && strings.Contains(draft, "?") && k.MayAsk(ctx, draft, work) == nil:
		ruling := k.pass(draft, append(weighed.proofs, models.Proof{Need: clarified, Quote: draft}))
		ruling.Waiting = true
		return ruling, nil
	}
	return Ruling{Reasons: weighed.missing, Act: weighed.tool != "", Tool: weighed.tool}, nil
}

func (k *Keeper) matter(work Work, draft string, doubts []string) string {
	var b strings.Builder
	b.WriteString("## Задание\n" + k.Order.Task + "\n\n## Требования\n")
	writeNeeds(&b, k.Order.Needs)
	if k.Order.Complaint {
		b.WriteString("\nПавел недоволен прошлым ответом. Объяснение прежнего результата требование не выполняет.\n")
	}
	if k.Facts != "" {
		b.WriteString("\n## Что бот видит сам\n" + clip(k.Facts, factsShown) + "\n")
	}
	b.WriteString("\n## Последние слова переписки\n" + k.Dialog + "\n")
	if earlier := k.lately(); len(earlier) > 0 {
		b.WriteString("\n## Прошлые ответы бота\n")
		for _, e := range earlier {
			b.WriteString("- " + clip(e, earlierText) + "\n")
		}
	}
	b.WriteString("\n## Сделано инструментами после слов Павла\n")
	if len(work.Effects) == 0 {
		b.WriteString("Ничего не изменено.\n")
	}
	for _, e := range work.Effects {
		fmt.Fprintf(&b, "- %s: %s\n", e.Tool, clip(e.Output, effectShown))
	}
	if len(work.Reads) > 0 {
		b.WriteString("\n## Прочитано инструментами\n")
		for _, r := range work.Reads[max(0, len(work.Reads)-readsShown):] {
			b.WriteString("- " + clip(r, readShown) + "\n")
		}
	}
	if len(work.Failed) > 0 {
		b.WriteString("\n## Не сработало\n")
		for _, f := range work.Failed {
			b.WriteString("- " + f.Title + ": " + f.Why + "\n")
		}
	}
	if len(doubts) > 0 {
		b.WriteString("\n## Сомнения кода\n")
		for i, d := range doubts {
			fmt.Fprintf(&b, "%d. %s\n", i+1, d)
		}
	}
	for _, s := range work.Shown {
		b.WriteString("\n## Показано Павлу карточкой\n" + clip(s, readShown) + "\n")
	}
	if draft == "" {
		b.WriteString("\n## Ответ, который собираются отправить\n(только карточка, без текста)\n")
	} else {
		b.WriteString("\n## Ответ, который собираются отправить\n" + draft + "\n")
	}
	return b.String()
}

func (k *Keeper) lately() []string {
	return k.Earlier[:min(len(k.Earlier), earlierMost)]
}

type weighing struct {
	proofs  []models.Proof
	missing []string
	wrong   []string
	tool    string
}

func (k *Keeper) weigh(got verdict, work Work, draft string, doubts []string) weighing {
	var out weighing
	seen := draft + "\n" + strings.Join(work.Shown, "\n")
	for _, e := range work.Effects {
		seen += "\n" + e.Tool + " " + e.Input + " " + e.Output
	}
	judged := map[int]metNeed{}
	for _, n := range got.Needs {
		judged[n.ID] = n
	}
	for _, need := range k.Order.Needs {
		n, ok := judged[need.ID]
		where := seen
		if need.Check == models.NeedChange && !k.touched(need, work.Effects) {
			where = work.refusals()
			n.Met = n.Met && where != ""
		}
		switch {
		case !ok:
			out.missing = append(out.missing, "Не подтверждено: "+need.Must+".")
		case !n.Met:
			out.missing = append(out.missing, strings.TrimSpace("Не выполнено: "+need.Must+". "+n.Why))
			if need.Check == models.NeedChange && out.tool == "" {
				out.tool = usable(need.Tool)
			}
		case !found(n.Quote, where):
			out.missing = append(out.missing, "Не подтверждено ни ответом, ни инструментами: "+need.Must+".")
		default:
			out.proofs = append(out.proofs, models.Proof{Need: need.Must, Quote: n.Quote})
		}
	}
	if strings.Contains(draft, "?") && got.Question != questionNeeded {
		out.wrong = append(out.wrong, "Вопрос Павлу не нужен: ответ найди в данных или реши сам.")
	}
	settled := map[int]doubt{}
	for _, d := range got.Doubts {
		settled[d.ID] = d
	}
	for i, text := range doubts {
		if d := settled[i+1]; !d.OK {
			out.wrong = append(out.wrong, text)
		}
	}
	for _, f := range got.Faults {
		if words, known := faultWords[f.Kind]; known && strings.TrimSpace(f.Quote) != "" && found(f.Quote, draft) {
			out.wrong = append(out.wrong, "В ответе "+words+": «"+clip(f.Quote, 120)+"».")
		}
	}
	return out
}

type necessity struct {
	Needed bool   `json:"needed"`
	Why    string `json:"why"`
	Choose string `json:"choose"`
}

func (k *Keeper) MayAsk(ctx context.Context, question string, work Work) error {
	if k.noQuestions() {
		return fmt.Errorf("вопрос не показан: Павел ждёт результата, а не вопроса. Реши сам и сделай")
	}
	got, err := askObject[necessity](ctx, k.Ask, k.Model, PurposeJudge, k.Asking, k.matter(work, "Вопрос Павлу: "+question, nil))
	if err != nil {
		return fmt.Errorf("вопрос не показан: проверить, нужен ли он, сейчас нельзя. Реши сам")
	}
	if got.Needed {
		return nil
	}
	return fmt.Errorf("вопрос не показан, он лишний: %s. Реши сам: %s", strings.TrimRight(got.Why, ". "), got.Choose)
}
