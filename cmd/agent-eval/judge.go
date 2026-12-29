package main

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	bot "github.com/PaulRychkov/motivation-bot"
	"github.com/PaulRychkov/motivation-bot/internal/agent/gate"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/agent/run"
	"github.com/PaulRychkov/motivation-bot/internal/config"
)

const (
	judgedLineMost  = 4 << 20
	judgeAnswerTime = 2 * time.Minute
)

type judged struct {
	Case   string `json:"case"`
	Matter string `json:"matter"`
	Reply  string `json:"reply,omitempty"`
	Good   *bool  `json:"good,omitempty"`
	Flaw   string `json:"flaw,omitempty"`
}

type judgeTape struct {
	mu   sync.Mutex
	file *os.File
	mark string
}

func judgePrompt() string { return prompts.New("", bot.PromptsFS, run.Fallbacks).Get("judge") }

func openTape(path string) (*judgeTape, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &judgeTape{file: file, mark: strings.TrimSpace(judgePrompt())}, nil
}

func (t *judgeTape) close() {
	if t != nil {
		_ = t.file.Close()
	}
}

func (t *judgeTape) asked(request []byte) bool {
	_, ours := t.matterOf(request)
	return ours
}

func (t *judgeTape) matterOf(request []byte) (string, bool) {
	if t == nil {
		return "", false
	}
	var asked struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(request, &asked) != nil || len(asked.Messages) < 2 {
		return "", false
	}
	return plainContent(asked.Messages[1].Content), strings.TrimSpace(plainContent(asked.Messages[0].Content)) == t.mark
}

func (t *judgeTape) keep(id string, request, answer []byte) {
	matter, ours := t.matterOf(request)
	if !ours {
		return
	}
	var got struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	line := judged{Case: id, Matter: matter}
	if json.Unmarshal(answer, &got) == nil && len(got.Choices) > 0 {
		line.Reply = got.Choices[0].Message.Content
	}
	raw, _ := json.Marshal(line)
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = t.file.Write(append(raw, '\n'))
}

func plainContent(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

func readJudged(path string) ([]judged, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var out []judged
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, judgedLineMost)
	for lines.Scan() {
		var d judged
		if err := json.Unmarshal(lines.Bytes(), &d); err != nil {
			return nil, err
		}
		if d.Good != nil {
			out = append(out, d)
		}
	}
	return out, lines.Err()
}

func weighDrafts(args []string) error {
	flags := flag.NewFlagSet("judge", flag.ExitOnError)
	in := flags.String("in", "", "drafts with the expected verdict, one JSON object a line")
	parallel := flags.Int("parallel", 4, "drafts weighed at once")
	times := flags.Int("times", 1, "times every draft is weighed")
	prompted := flags.String("prompt", "", "file with the judge's prompt to try instead of the built-in one")
	effort := flags.String("effort", "", "reasoning effort to try instead of the configured one")
	if err := flags.Parse(args); err != nil {
		return err
	}
	drafts, err := readJudged(*in)
	if err != nil {
		return err
	}
	cfg := config.Load()
	llm := openrouter.New(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL)
	llm.ReasoningEffort, llm.Interchangeable = cmp.Or(*effort, cfg.LLMReasoningEffort), cfg.DialogModels()
	var mu sync.Mutex
	var spent openrouter.Usage
	ask := func(ctx context.Context, _ string, req openrouter.ChatRequest) (openrouter.Message, error) {
		ctx, cancel := context.WithTimeout(ctx, judgeAnswerTime)
		defer cancel()
		reply, err := llm.Chat(ctx, req)
		mu.Lock()
		defer mu.Unlock()
		spent = spent.Plus(reply.Usage)
		return reply, err
	}
	prompt := judgePrompt()
	if *prompted != "" {
		raw, err := os.ReadFile(*prompted)
		if err != nil {
			return err
		}
		prompt = string(raw)
	}
	var wait sync.WaitGroup
	slots := make(chan struct{}, max(1, *parallel))
	started := time.Now()
	var goodHeld, badPassed, good, bad, failed int
	for _, d := range drafts {
		for range max(1, *times) {
			slots <- struct{}{}
			wait.Go(func() {
				defer func() { <-slots }()
				got, err := gate.Weigh(context.Background(), ask, cmp.Or(cfg.LLMCheckModel, cfg.LLMModel), prompt, d.Matter)
				missing := strings.Join(got.Reasons(), " | ")
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err != nil:
					failed++
					fmt.Printf("СБОЙ %s: %v\n", d.Case, err)
				case *d.Good:
					good++
					if missing != "" {
						goodHeld++
						fmt.Printf("ЗРЯ ЗАДЕРЖАН %s: %s\n", d.Case, oneLine(missing, 300))
					}
				default:
					bad++
					if missing == "" {
						badPassed++
						fmt.Printf("ПРОПУЩЕН %s: %s\n", d.Case, oneLine(d.Flaw, 300))
					} else {
						fmt.Printf("пойман %s: %s ← %s\n", d.Case, oneLine(missing, 200), oneLine(d.Flaw, 200))
					}
				}
			})
		}
	}
	wait.Wait()
	fmt.Printf("верных %d, из них задержано зря %d; негодных %d, из них пропущено %d; сбоев %d\n", good, goodHeld, bad, badPassed, failed)
	fmt.Printf("рассуждение %s: запросов %d, токенов на входе %d, на выходе %d, из них рассуждений %d, $%.4f, %.0f с\n", llm.ReasoningEffort, len(drafts)*max(1, *times), spent.PromptTokens, spent.CompletionTokens, spent.ReasoningTokens, spent.CostUSD, time.Since(started).Seconds())
	return nil
}
