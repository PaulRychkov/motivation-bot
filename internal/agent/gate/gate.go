package gate

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	PurposeJudge = "Проверяю, выполнена ли просьба"

	inputShown  = 1200
	outputShown = 12000
	shownInAll  = 60000
	beforeInAll = 20000
	beforeShown = 4000
	quoteShown  = 500
	saidShown   = 6
	aloneShare  = 0.6

	emptyReply  = "Ответа нет."
	fulfilled   = "просьба Павла выполнена"
	nothingDone = "Инструменты не вызывались.\n"
	failedMark  = " — НЕ ВЫПОЛНЕНО"
	hiddenCalls = "(ещё вызовов раньше: %d)\n"

	noticedTitle = "\n## Замечено программой\n"
	lateNoted    = "Это второй, поздний ответ: первый Павел уже получил, тогда не хватило данных. В asks пиши только то, на что их тогда не хватило."
	cardAlone    = "(словами ответа нет: Павел видит карточку записи)"
)

type Keeper struct {
	Ask     Ask
	Model   string
	Prompt  string
	Order   models.Order
	Dialog  string
	State   string
	Before  []models.ToolCall
	Replied []string
	Carded  bool
	Late    bool
}

type Ruling struct {
	Permit  *models.Permit
	Text    string
	Reasons []string
	Spare   string
	Kept    float64
	Untrue  bool
	Missing []string
}

func (r Ruling) Passed() bool { return r.Permit != nil }

func Pass(order models.Order, text, need string) Ruling {
	text = strings.TrimSpace(text)
	proof := models.Proof{Need: need, Quote: clip(text, quoteShown)}
	return Ruling{Text: text, Permit: &models.Permit{Order: order.ID, Digest: models.TextDigest(text), Proofs: []models.Proof{proof}}}
}

func (k *Keeper) Rule(ctx context.Context, calls []models.ToolCall, draft string) (Ruling, error) {
	draft = strings.TrimSpace(draft)
	if draft == "" {
		if !k.Carded {
			return Ruling{Reasons: []string{emptyReply}}, nil
		}
		return k.ruleCard(ctx, calls)
	}
	got, err := Weigh(ctx, k.Ask, k.Model, k.Prompt, k.matter(calls, draft))
	if err != nil {
		return Ruling{}, fmt.Errorf("проверка ответа: %w", err)
	}
	return k.ruled(draft, got), nil
}

func (k *Keeper) ruleCard(ctx context.Context, calls []models.ToolCall) (Ruling, error) {
	got, err := Weigh(ctx, k.Ask, k.Model, k.Prompt, k.matter(calls, cardAlone))
	if err != nil {
		return Ruling{}, fmt.Errorf("проверка записи: %w", err)
	}
	got.Extra, got.Baseless, got.doubtful = nil, nil, nil
	if len(got.Reasons()) == 0 {
		return Pass(k.Order, "", fulfilled), nil
	}
	return k.ruled(cardAlone, got).silent(), nil
}

func (r Ruling) silent() Ruling {
	r.Spare, r.Kept = "", 0
	return r
}

func (k *Keeper) ruled(draft string, got Weighed) Ruling {
	reasons := got.Reasons()
	spare, whole, cut := without(draft, slices.Concat(got.Extra, got.doubtful))
	if len(reasons) == 0 {
		if len(got.Extra) > 0 && cut && whole && (spare != "" || k.Carded) && !beheaded(draft, spare) {
			return Pass(k.Order, spare, fulfilled)
		}
		return Pass(k.Order, draft, fulfilled)
	}
	kept := float64(utf8.RuneCountInString(spare)) / float64(utf8.RuneCountInString(draft))
	if got.idle || kept < aloneShare && !strings.HasPrefix(draft, firstLine(spare)) {
		spare, kept = "", 0
	}
	return Ruling{Reasons: reasons, Spare: spare, Missing: got.missing, Untrue: len(got.Undone)+len(got.Unasked) == 0, Kept: kept}
}

func beheaded(draft, spare string) bool {
	at := strings.Index(draft, firstLine(spare))
	return at > 0 && !strings.HasSuffix(strings.TrimRight(draft[:at], " \t"), "\n")
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	sentence := strings.TrimSpace(sentenceRe.FindString(line))
	if sentence == "" {
		return line
	}
	return sentence
}

func (k *Keeper) matter(calls []models.ToolCall, draft string) string {
	var b strings.Builder
	b.WriteString("## Что известно сейчас\n" + strings.TrimSpace(k.State) + "\n")
	b.WriteString("\n## Переписка\n" + k.Dialog)
	if len(k.Before) > 0 {
		b.WriteString("\n## Что инструменты вернули в прошлых ходах\n" + callsText(k.Before, beforeInAll, beforeShown))
	}
	b.WriteString("\n## Слова Павла, на которые отвечает помощник\n")
	said := k.Order.Said
	if len(said) > saidShown {
		said = said[len(said)-saidShown:]
	}
	b.WriteString(strings.TrimSpace(strings.Join(said, "\n")) + "\n")
	b.WriteString("\n## Что сделали инструменты после этих слов\n" + callsText(calls, shownInAll, outputShown))
	if seen := k.noticed(draft, b.String()); len(seen) > 0 {
		b.WriteString(noticedTitle + "- " + strings.Join(seen, "\n- ") + "\n")
	}
	b.WriteString("\n## Черновик ответа\n" + draft + "\n")
	return b.String()
}

func (k *Keeper) noticed(draft, evidence string) []string {
	var out []string
	if k.Late {
		out = append(out, lateNoted)
	}
	if said := echoOf(draft, k.Replied); said != "" {
		out = append(out, fmt.Sprintf(echoNoted, clip(said, quoteShown)))
	}
	if score := unknownScore(draft, evidence); score != "" {
		out = append(out, fmt.Sprintf(scoreNoted, score))
	}
	if word := alienWord(draft, evidence); word != "" {
		out = append(out, fmt.Sprintf(alienNoted, word))
	}
	return out
}

func callsText(calls []models.ToolCall, inAll, each int) string {
	if len(calls) == 0 {
		return nothingDone
	}
	var parts []string
	left, hidden := inAll, 0
	for i := len(calls) - 1; i >= 0; i-- {
		c, mark := calls[i], ""
		if c.Failed {
			mark = failedMark
		}
		part := fmt.Sprintf("- %s %s%s:\n%s\n", c.Tool, clip(c.Input, inputShown), mark, clip(c.Output, each))
		if left -= len([]rune(part)); left < 0 && len(parts) > 0 {
			hidden = i + 1
			break
		}
		parts = append([]string{part}, parts...)
	}
	text := strings.Join(parts, "")
	if hidden > 0 {
		text = fmt.Sprintf(hiddenCalls, hidden) + text
	}
	return text
}

func Note(r Ruling) string {
	return "Черновик не отправлен:\n- " + strings.Join(r.Reasons, "\n- ") +
		"\nИсправь только названное, остальное сохрани: верные части ответа, данные, предупреждение и более безопасный вариант не выбрасывай. Не сделано дело — сделай его инструментом; число или вывод неверны — поставь верные из данных или источника, а вычеркни только то, чему нет замены; сделано лишнее — верни, как было (еду — edit_meal с undo). Данные, о которых Павел сейчас не просил, не трогай. Напиши новый ответ целиком, о проверке Павлу не пиши."
}
