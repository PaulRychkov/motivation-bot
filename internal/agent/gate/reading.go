package gate

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/datatypes"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	PurposeOrder = "Разбираю задание"
	PurposeJudge = "Принимаю ответ"

	NoTool       = "none"
	needsAtMost  = 6
	toolAbout    = 110
	dayShown     = 3000
	saidInPrompt = 6
)

type Reader struct {
	Ask    Ask
	Model  string
	Prompt string
}

type Request struct {
	Said     []string
	Previous *models.Order
	Dialog   string
	Day      string
	Writers  []openrouter.Tool
}

type readNeed struct {
	Must  string `json:"must"`
	Check string `json:"check"`
	Tool  string `json:"tool"`
}

type reading struct {
	Continues bool       `json:"continues"`
	Complaint bool       `json:"complaint"`
	Task      string     `json:"task"`
	Needs     []readNeed `json:"needs"`
	Format    struct {
		OnlyNumbers int  `json:"only_numbers"`
		MaxWords    int  `json:"max_words"`
		NoQuestions bool `json:"no_questions"`
	} `json:"format"`
}

func (r Reader) Read(ctx context.Context, in Request, order models.Order) (read models.Order, continues bool, err error) {
	got, err := askObject[reading](ctx, r.Ask, r.Model, PurposeOrder, r.Prompt, in.text())
	if err != nil {
		return order, false, fmt.Errorf("разбор задания: %w", err)
	}
	return got.order(in, order), got.Continues, nil
}

func (in Request) text() string {
	var b strings.Builder
	b.WriteString("## Инструменты, которые меняют данные\n")
	for _, t := range in.Writers {
		about, _, _ := strings.Cut(t.Function.Description, ". ")
		fmt.Fprintf(&b, "- %s — %s\n", t.Function.Name, clip(about, toolAbout))
	}
	if p := in.Previous; p != nil && p.Task != "" {
		b.WriteString("\n## Прошлое задание\n" + p.Task + "\n")
		writeNeeds(&b, p.Needs)
		if p.Status == models.OrderAnswered {
			b.WriteString("Ответ на него отправлен, но принял ли его Павел, видно только по его новым словам.\n")
		} else {
			b.WriteString("Оно ещё не выполнено.\n")
		}
	}
	if in.Day != "" {
		b.WriteString(clip(strings.TrimRight(in.Day, "\n"), dayShown) + "\n")
	}
	b.WriteString("\n## Переписка\n" + in.Dialog + "\n\n## Новые слова Павла\n")
	said := in.Said
	if len(said) > saidInPrompt {
		said = said[len(said)-saidInPrompt:]
	}
	b.WriteString(strings.Join(said, "\n"))
	return b.String()
}

func writeNeeds(b *strings.Builder, needs []models.OrderNeed) {
	for _, n := range needs {
		fmt.Fprintf(b, "%d. %s [%s", n.ID, n.Must, n.Check)
		if n.Tool != "" {
			b.WriteString(", " + n.Tool)
		}
		b.WriteString("]\n")
	}
}

func (g reading) order(in Request, out models.Order) models.Order {
	asked := strings.Join(in.Said, "\n")
	out.Complaint = g.Complaint || Complains(asked)
	out.Task = strings.TrimSpace(g.Task)
	if out.Task == "" {
		out.Task = asked
	}
	writers := map[string]bool{}
	for _, t := range in.Writers {
		writers[t.Function.Name] = true
	}
	var needs []models.OrderNeed
	for _, n := range g.Needs {
		if n.Must = strings.TrimSpace(n.Must); n.Must == "" || len(needs) == needsAtMost {
			continue
		}
		need := models.OrderNeed{ID: len(needs) + 1, Must: n.Must, Check: models.NeedText}
		switch {
		case writers[n.Tool]:
			need.Check, need.Tool = models.NeedChange, n.Tool
		case n.Check == models.NeedChange && n.Tool != NoTool:
			need.Check = models.NeedChange
		case n.Check == models.NeedChange:
			need.Tool = NoTool
		}
		needs = append(needs, need)
	}
	if out.Complaint && !changes(needs) {
		for _, before := range previousNeeds(in.Previous) {
			if before.Check == models.NeedChange {
				needs = append(needs, models.OrderNeed{ID: len(needs) + 1, Must: "исправлено то, что Павел забраковал: " + before.Must, Check: models.NeedChange, Tool: before.Tool})
				break
			}
		}
	}
	if len(needs) == 0 {
		needs = append(needs, models.OrderNeed{ID: 1, Must: "ответ по существу на слова Павла: " + asked, Check: models.NeedText})
	}
	out.Needs = needs
	format := models.OrderFormat{OnlyNumbers: max(0, g.Format.OnlyNumbers), MaxWords: max(0, g.Format.MaxWords), NoQuestions: g.Format.NoQuestions}
	out.Format = datatypes.NewJSONType(format)
	return out
}

func previousNeeds(p *models.Order) []models.OrderNeed {
	if p == nil {
		return nil
	}
	return p.Needs
}

func changes(needs []models.OrderNeed) bool {
	for _, n := range needs {
		if n.Check == models.NeedChange {
			return true
		}
	}
	return false
}

func Statement(o models.Order) string {
	var b strings.Builder
	b.WriteString("\n\n## Задание, которое надо выполнить сейчас\n" + o.Task + "\nОтвет уйдёт Павлу, только когда выполнено всё:\n")
	for _, n := range o.Needs {
		fmt.Fprintf(&b, "%d. %s\n", n.ID, n.Must)
	}
	if f := o.Format.Data(); f.OnlyNumbers > 0 {
		fmt.Fprintf(&b, "В ответе только числа, их ровно %d, без предложений.\n", f.OnlyNumbers)
	} else if f.MaxWords > 0 {
		fmt.Fprintf(&b, "В ответе не больше %d слов.\n", f.MaxWords)
	}
	if o.Format.Data().NoQuestions || o.Complaint && o.Attempts == 0 {
		b.WriteString("Вопросов Павлу не задавай.\n")
	}
	if o.Complaint {
		b.WriteString("Павел недоволен прошлым ответом: нужен новый результат, а не объяснение прежнего.\n")
	}
	if len(o.Effects) > 0 {
		b.WriteString("По этому заданию уже сделано инструментами, не повторяй:\n")
		for _, e := range o.Effects {
			fmt.Fprintf(&b, "- %s: %s\n", e.Tool, clip(e.Output, effectShown))
		}
	}
	return b.String()
}
