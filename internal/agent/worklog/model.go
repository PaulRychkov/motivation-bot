package worklog

import (
	"strings"

	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/texts"
)

const (
	PurposePhoto   = "Разбираю фото"
	PurposeSearch  = "Ищу в интернете"
	PurposeMessage = "Пишу сообщение"
	PurposeHelper  = "Помощник"

	TitleActions = "Выбираю действия"
	TitleAnswer  = "Пишу ответ"
)

type Call struct {
	Name string
	Args string
}

func Model(purpose string, calls []Call, answer, failure string) (title, summary, reason string) {
	title = purpose
	switch {
	case title != "":
	case len(calls) > 0:
		title = TitleActions
	default:
		title = TitleAnswer
	}
	if failure != "" {
		return title, "", LLMError(failure)
	}
	if len(calls) == 0 {
		return title, texts.Shorten(answer, summaryLimit), ""
	}
	titles := make([]string, 0, len(calls))
	for _, c := range calls {
		titles = append(titles, Tool(c.Name, c.Args, "", "").Title)
	}
	return title, texts.Shorten(strings.Join(titles, "; "), summaryLimit), ""
}

func CallFields(calls []Call) []models.Field {
	var out []models.Field
	for _, c := range calls {
		entry := Tool(c.Name, c.Args, "", "")
		var args []string
		for _, f := range entry.Request {
			args = append(args, f.Label+": "+f.Value)
		}
		out = append(out, models.Field{Label: entry.Title, Value: strings.Join(args, "; ")})
	}
	return out
}
