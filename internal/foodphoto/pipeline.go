package foodphoto

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
)

const (
	temperature      = 0.1
	requestsMost     = 3
	defaultSearchFor = 3 * time.Second
	previousKept     = 6000
)

var (
	ErrNoImages = errors.New("нет снимков")
	ErrNoModel  = errors.New("модель не настроена")
)

type Ask func(ctx context.Context, req openrouter.ChatRequest) (openrouter.Message, error)

type Pipeline struct {
	Tables        *portion.Tables
	Catalogue     portion.Catalogue
	Ask           Ask
	Model         string
	Prompt        string
	Pace          *Pacer
	Cache         Cache
	MaxTokens     int
	SearchTimeout time.Duration
}

type Input struct {
	Images   []string
	Caption  string
	Priority Priority
	Waiting  func(queued int)
}

type Outcome struct {
	Vision   portion.Vision
	Result   portion.PhotoResult
	Raw      string
	Replies  []string
	Requests int
	Cached   int
	Problems []string
}

func (p *Pipeline) Analyze(ctx context.Context, in Input) (Outcome, error) {
	var out Outcome
	if len(in.Images) == 0 {
		return out, ErrNoImages
	}
	if p.Ask == nil || p.Tables == nil {
		return out, ErrNoModel
	}
	conv := conversation{system: RenderPrompt(p.Prompt, p.Tables), user: UserText(len(in.Images), in.Caption), images: in.Images}
	text, err := p.exchange(ctx, in, &out, conv)
	if err != nil {
		return out, err
	}
	out.Raw = text
	v, perr := portion.ParseVision(text)
	if perr != nil {
		out.Problems = append(out.Problems, "ответ модели не разобран, повторный запрос")
		retry := conv
		retry.user = conv.user + "\n\n" + retryNotice + " " + strictReminder
		text, err = p.exchange(ctx, in, &out, retry)
		if err != nil {
			return out, err
		}
		out.Raw = text
		if v, perr = portion.ParseVision(text); perr != nil {
			return out, fmt.Errorf("ответ модели не разобран: %w", perr)
		}
	}
	if v.IsFood() && out.Requests+out.Cached < requestsMost {
		if gaps := v.Gaps(); len(gaps) > 0 {
			v = p.fillGaps(ctx, in, &out, conv, text, v, gaps)
		}
	}
	out.Vision = v
	out.Result = p.Tables.Reconcile(v)
	return out, nil
}

func (p *Pipeline) fillGaps(ctx context.Context, in Input, out *Outcome, conv conversation, previous string, v portion.Vision, gaps []portion.Gap) portion.Vision {
	ask := conv
	ask.earlier = []openrouter.Message{{Role: "assistant", Content: clip(previous, previousKept)}}
	ask.followUp = v.Question(gaps) + " " + strictReminder
	text, err := p.exchange(ctx, in, out, ask)
	if err != nil {
		out.Problems = append(out.Problems, "запрос недостающего не удался: "+err.Error())
		return v
	}
	patch, perr := portion.ParseVision(text)
	if perr != nil {
		out.Problems = append(out.Problems, "ответ на запрос недостающего не разобран")
		return v
	}
	if v.Fill(patch) == 0 {
		out.Problems = append(out.Problems, "модель не дополнила недостающее")
	}
	return v
}

type conversation struct {
	system   string
	user     string
	images   []string
	earlier  []openrouter.Message
	followUp string
}

func (c conversation) messages() []openrouter.Message {
	msgs := []openrouter.Message{{Role: "system", Content: c.system}, {Role: "user", Content: c.user, Images: c.images}}
	msgs = append(msgs, c.earlier...)
	if c.followUp != "" {
		msgs = append(msgs, openrouter.Message{Role: "user", Content: c.followUp})
	}
	return msgs
}

func (p *Pipeline) key(msgs []openrouter.Message) string {
	parts := []string{p.Model}
	for _, m := range msgs {
		parts = append(parts, m.Role, m.Content)
		parts = append(parts, m.Images...)
	}
	return cacheKey(parts...)
}

func (p *Pipeline) exchange(ctx context.Context, in Input, out *Outcome, conv conversation) (string, error) {
	msgs := conv.messages()
	key := p.key(msgs)
	if p.Cache != nil {
		if text, ok := p.Cache.Get(key); ok {
			out.Cached++
			out.Replies = append(out.Replies, text)
			return text, nil
		}
	}
	if p.Pace != nil {
		if in.Waiting != nil && p.Pace.Busy(in.Priority) {
			in.Waiting(p.Pace.Queued() + 1)
		}
		if err := p.Pace.Wait(ctx, in.Priority); err != nil {
			return "", err
		}
	}
	msg, err := p.Ask(ctx, openrouter.ChatRequest{Model: p.Model, Temperature: openrouter.Float(temperature), MaxTokens: p.MaxTokens, Messages: msgs})
	out.Requests++
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(msg.Content)
	if text == "" {
		return "", errors.New("пустой ответ модели")
	}
	out.Replies = append(out.Replies, text)
	if p.Cache != nil && keepable(text) {
		p.Cache.Put(key, text)
	}
	return text, nil
}

func keepable(text string) bool {
	_, err := portion.ParseVision(text)
	return err == nil
}

func clip(text string, limit int) string {
	r := []rune(text)
	if len(r) <= limit {
		return text
	}
	return string(r[:limit])
}

func (p *Pipeline) Estimate(ctx context.Context, lines []portion.Line) portion.Result {
	timeout := p.SearchTimeout
	if timeout <= 0 {
		timeout = defaultSearchFor
	}
	est := portion.Estimator{Tables: p.Tables, Foods: p.Catalogue, SearchTimeout: timeout}
	return est.Estimate(ctx, lines)
}
