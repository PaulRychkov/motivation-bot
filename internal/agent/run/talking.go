package run

import (
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	topicLasts = 45 * time.Minute
	topicLeast = 3
)

type talking struct {
	user  []string
	asked string
	last  string
}

func listen(now time.Time, asked string, history []models.DialogMessage) talking {
	t := talking{asked: asked}
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		switch m.Role {
		case models.RoleUser:
			if now.Sub(m.CreatedAt) <= topicLasts || len(t.user) < topicLeast {
				t.user = append(t.user, m.Text())
			}
		case models.RoleAssistant:
			if m.DeletedAt == nil && t.last == "" {
				t.last = m.Text()
			}
		}
	}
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
