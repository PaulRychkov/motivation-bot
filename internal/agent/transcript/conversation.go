package transcript

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	windowLeast  = 30
	windowMost   = 50
	anchorEvery  = 8
	callKept     = 1500
	photoKept    = 3000
	currentKept  = 12000
	inputKept    = 1500
	PhotoTool    = "look_at_photo"
	failedPrefix = "не выполнено: "
)

type moment struct {
	at      time.Time
	message *models.DialogMessage
	call    *models.ToolCall
	limit   int
	note    string
}

const quotedKept = 90

func replyNote(history []models.DialogMessage, m models.DialogMessage) string {
	if m.ReplyToID == nil {
		return ""
	}
	for _, target := range history {
		if target.ID == *m.ReplyToID {
			return fmt.Sprintf("\n[это ответ на сообщение #%s: «%s»]", target.Ref(), logic.ShortText(target.Text(), quotedKept))
		}
	}
	return "\n[это ответ на сообщение #" + models.DialogMessage{ID: *m.ReplyToID}.Ref() + "]"
}

func windowed(history []models.DialogMessage) []models.DialogMessage {
	shown := recent(history, 0)
	if len(shown) <= windowLeast {
		return shown
	}
	oldest, latest := max(0, len(shown)-windowMost), len(shown)-windowLeast
	for i := oldest; i <= latest; i++ {
		if shown[i].ID[0]%anchorEvery == 0 {
			return shown[i:]
		}
	}
	return shown[latest:]
}

func callLimit(c models.ToolCall, current bool) int {
	switch {
	case current:
		return currentKept
	case c.Tool == PhotoTool:
		return photoKept
	}
	return callKept
}

func calledSince(orders []models.Order, current models.Order, since time.Time) []moment {
	type key struct {
		tool string
		at   int64
	}
	seen := map[key]bool{}
	var out []moment
	add := func(order models.Order, now bool) {
		for i := range order.Calls {
			c := &order.Calls[i]
			k := key{c.Tool, c.At.UnixMicro()}
			if seen[k] || c.At.Before(since) {
				continue
			}
			seen[k] = true
			out = append(out, moment{at: c.At, call: c, limit: callLimit(*c, now)})
		}
	}
	add(current, true)
	for _, order := range orders {
		if order.ID != current.ID {
			add(order, false)
		}
	}
	return out
}

func validInput(input string) string {
	if json.Valid([]byte(input)) && strings.HasPrefix(strings.TrimSpace(input), "{") {
		return input
	}
	raw, err := json.Marshal(map[string]string{"text": input})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func clip(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return text
}

func (m moment) messages(loc *time.Location) []openrouter.Message {
	if m.message != nil {
		return []openrouter.Message{{Role: m.message.Role, Content: Label(*m.message, loc) + " " + strings.TrimSpace(m.message.Text()) + m.note}}
	}
	input := m.call.Input
	if len([]rune(input)) > inputKept && m.limit != currentKept {
		input = clip(input, inputKept)
	}
	call := openrouter.ToolCall{ID: "call_" + m.call.At.UTC().Format("20060102150405.000000"), Type: "function"}
	call.Function.Name, call.Function.Arguments = m.call.Tool, validInput(input)
	output := clip(m.call.Output, m.limit)
	if m.call.Failed {
		output = failedPrefix + output
	}
	return []openrouter.Message{
		{Role: models.RoleAssistant, ToolCalls: []openrouter.ToolCall{call}},
		{Role: "tool", ToolCallID: call.ID, Content: output},
	}
}

func Conversation(history []models.DialogMessage, orders []models.Order, current models.Order, loc *time.Location) []openrouter.Message {
	shown := windowed(history)
	var since time.Time
	if len(shown) > 0 {
		since = shown[0].CreatedAt
	}
	var moments []moment
	for i := range shown {
		moments = append(moments, moment{at: shown[i].CreatedAt, message: &shown[i], note: replyNote(history, shown[i])})
	}
	moments = append(moments, calledSince(orders, current, since)...)
	slices.SortStableFunc(moments, func(a, b moment) int { return a.at.Compare(b.at) })
	var out []openrouter.Message
	for _, m := range moments {
		out = append(out, m.messages(loc)...)
	}
	if len(out) > 0 && out[0].Role != models.RoleUser {
		out = append([]openrouter.Message{{Role: models.RoleUser, Content: opening}}, out...)
	}
	return out
}
