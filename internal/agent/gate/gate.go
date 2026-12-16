package gate

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/agent/talk"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	effectShown = 400
	readShown   = 500
	readsShown  = 6
	earlierMost = 3
	earlierText = 500
	factsShown  = 7000
)

type Failure struct {
	Title  string
	Why    string
	Writes bool
}

type Work struct {
	Effects []models.OrderEffect
	Reads   []string
	Failed  []Failure
	Shown   []string
	Answers []string
}

func (w Work) refusals() string {
	var out []string
	for _, f := range w.Failed {
		if f.Writes && !brokenInside(f.Why) {
			out = append(out, f.Why)
		}
	}
	return strings.Join(out, "\n")
}

type Keeper struct {
	Ask     Ask
	Model   string
	Prompt  string
	Asking  string
	Order   models.Order
	Facts   string
	Dialog  string
	Earlier []string
	Guard   talk.Guard
	Figures func(draft string) []string
	Aside   func(tool string) bool
}

type Ruling struct {
	Permit  *models.Permit
	Waiting bool
	Reasons []string
	Act     bool
	Tool    string
}

func (r Ruling) Passed() bool { return r.Permit != nil }

func (k *Keeper) Rule(ctx context.Context, work Work, draft string) (Ruling, error) {
	draft = strings.TrimSpace(draft)
	if draft == "" && len(work.Shown) == 0 {
		return Ruling{Reasons: []string{"Ответ пустой."}}, nil
	}
	if need, missing := k.undone(work); missing && !k.asks(draft) && work.refusals() == "" {
		return Ruling{Reasons: []string{"Не сделано: " + need.Must + ". Слова этого не заменяют: данные должен изменить инструмент."}, Act: true, Tool: usable(need.Tool)}, nil
	}
	if reasons := k.broken(work, draft); len(reasons) > 0 {
		return Ruling{Reasons: reasons}, nil
	}
	if proofs := k.plainResult(work, draft); len(proofs) > 0 {
		return k.pass(draft, proofs), nil
	}
	return k.judge(ctx, work, draft)
}

func usable(tool string) string {
	if tool == NoTool {
		return ""
	}
	return tool
}

func (k *Keeper) undone(work Work) (models.OrderNeed, bool) {
	for _, n := range k.Order.Needs {
		if n.Check == models.NeedChange && !k.touched(n, work.Effects) {
			return n, true
		}
	}
	return models.OrderNeed{}, false
}

func (k *Keeper) touched(n models.OrderNeed, effects []models.OrderEffect) bool {
	return slices.ContainsFunc(effects, func(e models.OrderEffect) bool {
		return e.Tool == n.Tool || k.Aside == nil || !k.Aside(e.Tool)
	})
}

func (k *Keeper) asks(draft string) bool {
	return strings.Contains(draft, "?") && !k.noQuestions()
}

func (k *Keeper) noQuestions() bool {
	untried := k.Order.Attempts == 0
	return k.Order.Complaint && untried || k.Order.Format.Data().NoQuestions || k.Guard.MayNotAsk()
}

func (k *Keeper) broken(work Work, draft string) []string {
	if draft == "" {
		return nil
	}
	reasons := k.Guard.Remarks(draft)
	format := k.Order.Format.Data()
	switch {
	case format.OnlyNumbers > 0 && !onlyFigures(draft, format.OnlyNumbers):
		reasons = append(reasons, fmt.Sprintf("Павел велел отвечать только числами: их ровно %d, предложений нет, рядом с числом разве что короткая подпись.", format.OnlyNumbers))
	case format.MaxWords > 0 && len(strings.Fields(draft)) > format.MaxWords:
		reasons = append(reasons, fmt.Sprintf("Павел велел отвечать коротко: не больше %d слов.", format.MaxWords))
	}
	if strings.Contains(draft, "?") && k.noQuestions() {
		reasons = append(reasons, "Вопрос вместо результата: реши сам и сделай.")
	}
	if words, dodged := dodges(draft); dodged && k.Order.Complaint && len(work.Failed) == 0 {
		reasons = append(reasons, "Вместо результата отказ или просьба к Павлу («"+words+"»). Сделай сам лучшее, что можно по имеющимся данным, и напиши результат.")
	}
	if claimsAbsence(draft) && !claimsAbsence(k.Facts) && len(work.Reads)+len(work.Failed) == 0 {
		reasons = append(reasons, "Ты пишешь, что данных нет, но не проверил. Посмотри инструментом (get_journal, read_chat или тот, где они лежат) и отвечай по прочитанному.")
	}
	if k.Order.Complaint && changes(k.Order.Needs) && sameFigures(draft, k.Earlier) {
		reasons = append(reasons, "Числа те же, что Павел уже забраковал. Сначала измени данные инструментом, потом напиши новые числа.")
	}
	return unique(reasons)
}

func (k *Keeper) plainResult(work Work, draft string) []models.Proof {
	exact := false
	for _, a := range work.Answers {
		exact = exact || strings.TrimSpace(a) == draft
	}
	if !exact {
		return nil
	}
	used := map[string]bool{}
	for _, e := range work.Effects {
		used[e.Tool] = true
	}
	var proofs []models.Proof
	for _, n := range k.Order.Needs {
		if n.Check != models.NeedChange || !used[n.Tool] {
			return nil
		}
		proofs = append(proofs, models.Proof{Need: n.Must, Quote: draft})
	}
	return proofs
}

func (k *Keeper) pass(draft string, proofs []models.Proof) Ruling {
	return Ruling{Permit: &models.Permit{Order: k.Order.ID, Digest: models.TextDigest(draft), Proofs: proofs}}
}

func (k *Keeper) Refuses(text string) error {
	reasons := k.broken(Work{}, strings.TrimSpace(text))
	if len(reasons) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(reasons, " "))
}

func Note(o models.Order, r Ruling) string {
	var b strings.Builder
	b.WriteString("Ответ не отправлен: он не выполняет задание Павла.\nЗадание: " + o.Task + "\n")
	for _, reason := range r.Reasons {
		b.WriteString("- " + reason + "\n")
	}
	switch {
	case r.Tool != "":
		b.WriteString("Вызови сейчас " + r.Tool + " или другой инструмент, который это делает.")
	case r.Act:
		b.WriteString("Вызови нужный инструмент сейчас.")
	default:
		b.WriteString("Сделай недостающее инструментами или напиши новый ответ целиком. О проверке Павлу не пиши.")
	}
	return b.String()
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
