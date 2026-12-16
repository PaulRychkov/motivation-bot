package run

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/talk"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	topicLasts     = 45 * time.Minute
	topicLeast     = 3
	ownWordsLasts  = 2 * time.Hour
	ownWordsAtMost = 12
)

type talking struct {
	user   []string
	asked  string
	last   string
	own    []string
	guard  talk.Guard
	silent bool
}

func listen(now time.Time, asked string, history []models.DialogMessage) talking {
	t := talking{asked: asked}
	var said []talk.Said
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		age := now.Sub(m.CreatedAt)
		switch m.Role {
		case models.RoleUser:
			said = append(said, talk.Said{At: m.CreatedAt, Text: m.Text()})
			if age <= topicLasts || len(t.user) < topicLeast {
				t.user = append(t.user, m.Text())
			}
		case models.RoleAssistant:
			if m.DeletedAt != nil {
				continue
			}
			if t.last == "" {
				t.last = m.Text()
			}
			if age <= ownWordsLasts && len(t.own) < ownWordsAtMost {
				t.own = append(t.own, m.Text())
			}
		}
	}
	t.guard = talk.Guard{Asked: asked, Memory: talk.Remember(t.own...), Wishes: talk.Listen(now, said)}
	t.silent = t.guard.MayNotAsk()
	return t
}

func (t talking) about(photos string) []string {
	return append(append([]string{}, t.user...), t.asked, photos, t.last)
}

func (t talking) spoken(photos string) []string {
	words := append(append([]string{}, t.user...), t.asked, photos)
	if strings.Contains(t.last, "?") {
		words = append(words, t.last)
	}
	return words
}

type results struct {
	line  string
	other int
}

func (r *results) take(step react.Step) {
	if tools.ActionLabel(step.Name) == "" {
		return
	}
	var out struct {
		Answer string `json:"answer"`
	}
	if json.Unmarshal([]byte(step.Output), &out) == nil && out.Answer != "" {
		r.line = out.Answer
		return
	}
	r.other++
}

func (t talking) settle(final string, done results, held bool) string {
	if done.line == "" {
		return t.guard.Settle(final, "")
	}
	if !held && done.other == 0 && !strings.Contains(t.asked, "?") {
		return done.line
	}
	text := t.guard.Settle(final, done.line)
	if strings.Contains(text, done.line) {
		return text
	}
	return done.line + "\n" + text
}
