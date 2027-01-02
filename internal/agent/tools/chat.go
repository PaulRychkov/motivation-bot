package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/transcript"
	"github.com/PaulRychkov/motivation-bot/internal/core/logic"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
)

const (
	dialogPage     = 40
	dialogPageMax  = 200
	journalLastMax = 50
	editsPerRun    = 4
)

type period struct {
	Date string `json:"date"`
	From string `json:"from"`
	To   string `json:"to"`
}

func (p period) empty() bool {
	return strings.TrimSpace(p.Date) == "" && strings.TrimSpace(p.From) == "" && strings.TrimSpace(p.To) == ""
}

func parsePastDay(s string, now time.Time) (string, error) {
	if strings.EqualFold(strings.TrimSpace(s), "позавчера") {
		return now.AddDate(0, 0, -2).Format("2006-01-02"), nil
	}
	day, err := ParseDay(s, now)
	if err != nil {
		return "", err
	}
	if day == strings.TrimSpace(s) {
		return day, nil
	}
	at, err := time.ParseInLocation("2006-01-02", day, now.Location())
	if err == nil && at.After(now) && at.Before(now.AddDate(0, 0, 8)) {
		day = at.AddDate(0, 0, -7).Format("2006-01-02")
	}
	return day, nil
}

func (p period) bounds(now time.Time) (from, to time.Time, err error) {
	day, err := parsePastDay(p.Date, now)
	if err != nil {
		return from, to, err
	}
	midnight, err := time.ParseInLocation("2006-01-02", day, now.Location())
	if err != nil {
		return from, to, err
	}
	if from, err = momentOn(p.From, midnight, midnight); err != nil {
		return from, to, fmt.Errorf("from: %w", err)
	}
	if to, err = momentOn(p.To, midnight, midnight.AddDate(0, 0, 1)); err != nil {
		return from, to, fmt.Errorf("to: %w", err)
	}
	if !to.After(from) {
		to = to.AddDate(0, 0, 1)
	}
	return from, to, nil
}

func momentOn(text string, midnight, missing time.Time) (time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return missing, nil
	}
	if at, err := time.Parse(time.RFC3339, text); err == nil {
		return at, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if at, err := time.ParseInLocation(layout, text, midnight.Location()); err == nil {
			return at, nil
		}
	}
	minute, err := ParseClock(text)
	if err != nil {
		return missing, err
	}
	return time.Date(midnight.Year(), midnight.Month(), midnight.Day(), minute/60, minute%60, 0, 0, midnight.Location()), nil
}

func periodProps(extra map[string]any) map[string]any {
	props := map[string]any{
		"date": prop("string", "день: YYYY-MM-DD, «сегодня», «вчера» или день недели"),
		"from": prop("string", "с какого времени, HH:MM или YYYY-MM-DD HH:MM"),
		"to":   prop("string", "по какое время, HH:MM или YYYY-MM-DD HH:MM"),
	}
	for k, v := range extra {
		props[k] = v
	}
	return props
}

func NewJournalTool(core *coreclient.Client, chatID int64, now Clock) *Static {
	s := NewStatic()
	s.Add("get_journal",
		"Журнал того, что было на самом деле, с датой, временем начала и конца каждого события и источником: сон, тренировки, события дня, помидоры, ноутбук, телефон, видео, задачи, сообщения, еда, вес. Без аргументов — текущий день от пробуждения. День считается до сна. «Когда в последний раз» — один вызов с last и kinds, дни не перебирай.",
		obj(periodProps(map[string]any{
			"kinds":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": logic.JournalKinds}, "description": "только эти виды; пусто — все"},
			"least_minutes": prop("integer", "не показывать события короче стольких минут"),
			"last":          prop("integer", "столько последних событий этих видов, в какой бы день они ни были; date не нужна"),
		})),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				period
				Kinds        []string `json:"kinds"`
				LeastMinutes int      `json:"least_minutes"`
				Last         int      `json:"last"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			q := models.JournalQuery{Kinds: in.Kinds, LeastMinutes: in.LeastMinutes, Last: min(in.Last, journalLastMax)}
			switch {
			case strings.TrimSpace(in.From) != "" || strings.TrimSpace(in.To) != "":
				from, to, err := in.bounds(now())
				if err != nil {
					return "", err
				}
				q.From, q.To = from, to
			case strings.TrimSpace(in.Date) != "":
				day, err := parsePastDay(in.Date, now())
				if err != nil {
					return "", err
				}
				if day != now().Format("2006-01-02") {
					q.Date = day
				}
			}
			journal, err := core.Journal(ctx, chatID, q)
			if err != nil {
				return "", err
			}
			return JournalText(journal), nil
		})
	return s
}

func JournalText(j models.Journal) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Журнал с %s до %s\n", j.From.Format("02.01 15:04"), j.To.Format("02.01 15:04"))
	if len(j.Entries) == 0 {
		b.WriteString("Событий нет.\n")
	}
	b.WriteString(j.Text)
	for _, m := range j.Missing {
		b.WriteString("Нет данных — " + m + "\n")
	}
	return b.String()
}

func beforeAsked(msgs []models.DialogMessage, asked []string) []models.DialogMessage {
	last := len(msgs)
	for last > 0 && msgs[last-1].Role == models.RoleUser && slices.ContainsFunc(asked, func(said string) bool {
		text := strings.TrimSpace(msgs[last-1].Text())
		return text != "" && strings.Contains(said, text)
	}) {
		last--
	}
	return msgs[:last]
}

func NewChatTool(core *coreclient.Client, chatID int64, now Clock, asked ...string) *Static {
	s := NewStatic()
	s.Add("read_chat",
		"Прочитать переписку с Павлом, включая сообщения, которые бот прислал сам, и нажатые кнопки: у каждого дата, время и номер. Сообщение, на которое ты сейчас отвечаешь, сюда не входит. Без аргументов — последние сообщения; можно за день, за промежуток или по словам.",
		obj(periodProps(map[string]any{
			"text":  prop("string", "искать сообщения с этими словами"),
			"limit": prop("integer", "сколько последних, по умолчанию 40"),
		})),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				period
				Text  string `json:"text"`
				Limit int    `json:"limit"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Limit <= 0 {
				in.Limit = dialogPage
			}
			q := models.DialogQuery{Text: strings.TrimSpace(in.Text), Limit: min(in.Limit, dialogPageMax)}
			if !in.empty() {
				from, to, err := in.bounds(now())
				if err != nil {
					return "", err
				}
				q.From, q.To = from, to
			}
			msgs, err := core.SearchDialog(ctx, chatID, q)
			if err != nil {
				return "", err
			}
			if text := transcript.Text(beforeAsked(msgs, asked), now().Location(), 0); text != "" {
				return text, nil
			}
			return "Сообщений нет.", nil
		})
	return s
}

func NewEditTools(core *coreclient.Client, chatID int64, checkEdit func(string) error) *Static {
	s := NewStatic()
	edits := 0
	s.Add("edit_message",
		"Исправить своё уже отправленное сообщение. Новый текст — сообщение целиком, без слов «исправлено». Ответ, о котором Павел сейчас спорит, так не меняй: исправь данные и ответь новым сообщением.",
		obj(map[string]any{
			"message": prop("string", "номер твоего сообщения из метки, например #1a2b3c4d"),
			"text":    prop("string", "верный текст сообщения целиком"),
		}, "message", "text"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Message string `json:"message"`
				Text    string `json:"text"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			text := transcript.Strip(in.Text)
			if checkEdit != nil {
				if err := checkEdit(text); err != nil {
					return "", err
				}
			}
			if edits >= editsPerRun {
				return "", fmt.Errorf("за один раз можно исправить не больше %d сообщений", editsPerRun)
			}
			m, err := core.EditMessage(ctx, chatID, in.Message, text)
			if err != nil {
				return "", err
			}
			edits++
			return MustJSON(map[string]any{"status": "исправлено", "message": "#" + m.Ref()}), nil
		})

	s.Add("delete_message",
		"Удалить своё сообщение из чата: когда он просит убрать именно сообщение или оно пришло дважды. «Удали» после разговора о еде, задаче или записи — это та запись, а не твой ответ.",
		obj(map[string]any{"message": prop("string", "номер сообщения из метки, например #1a2b3c4d")}, "message"),
		func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Message string `json:"message"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if edits >= editsPerRun {
				return "", fmt.Errorf("за один раз можно исправить не больше %d сообщений", editsPerRun)
			}
			m, err := core.DeleteMessage(ctx, chatID, in.Message)
			if err != nil {
				return "", err
			}
			edits++
			return MustJSON(map[string]any{"status": "удалено", "message": "#" + m.Ref()}), nil
		})
	return s
}
