package gate

import (
	"context"
	"fmt"
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	PurposeJudge = "Проверяю, выполнена ли просьба"

	inputShown  = 1200
	outputShown = 6000
	shownInAll  = 30000
	beforeInAll = 9000
	beforeShown = 1500
	quoteShown  = 500
	saidShown   = 6

	emptyReply  = "Ответа нет."
	notDone     = "Просьба не выполнена."
	fulfilled   = "просьба Павла выполнена"
	nothingDone = "Инструменты не вызывались.\n"
	failedMark  = " — НЕ ВЫПОЛНЕНО"
	hiddenCalls = "(ещё вызовов раньше: %d)\n"
)

type Keeper struct {
	Ask    Ask
	Model  string
	Prompt string
	Order  models.Order
	Dialog string
	State  string
	Before []models.ToolCall
}

type Ruling struct {
	Permit  *models.Permit
	Text    string
	Reasons []string
}

func (r Ruling) Passed() bool { return r.Permit != nil }

type verdict struct {
	Asks    string `json:"asks"`
	False   string `json:"false"`
	Done    bool   `json:"done"`
	Missing string `json:"missing"`
}

func Pass(order models.Order, text, need string) Ruling {
	text = strings.TrimSpace(text)
	proof := models.Proof{Need: need, Quote: clip(text, quoteShown)}
	return Ruling{Text: text, Permit: &models.Permit{Order: order.ID, Digest: models.TextDigest(text), Proofs: []models.Proof{proof}}}
}

func (k *Keeper) Rule(ctx context.Context, calls []models.ToolCall, draft string) (Ruling, error) {
	draft = strings.TrimSpace(draft)
	if draft == "" {
		return Ruling{Reasons: []string{emptyReply}}, nil
	}
	if invented := inventedScore(draft, k.matter(calls, ""), strings.Join(k.Order.Said, "\n")); invented != "" {
		return Ruling{Reasons: []string{invented}}, nil
	}
	got, err := askObject[verdict](ctx, k.Ask, k.Model, PurposeJudge, k.Prompt, k.matter(calls, draft))
	if err != nil {
		return Ruling{}, fmt.Errorf("проверка ответа: %w", err)
	}
	if got.Done {
		return Pass(k.Order, draft, fulfilled), nil
	}
	missing := strings.TrimSpace(got.Missing)
	if missing == "" {
		missing = strings.TrimSpace(got.False)
	}
	if missing == "" {
		missing = notDone
	}
	return Ruling{Reasons: []string{missing}}, nil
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
	b.WriteString("\n## Черновик ответа\n" + draft + "\n")
	return b.String()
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
	return "Черновик не отправлен. " + strings.Join(r.Reasons, " ") +
		"\nИсправь именно это: не сделано дело — сделай его инструментом, неверны слова — исправь слова. Данные, о которых Павел сейчас не просил, не трогай. Напиши новый ответ целиком, о проверке Павлу не пиши."
}
