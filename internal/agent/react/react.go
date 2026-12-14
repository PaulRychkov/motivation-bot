// Package react runs the dialog's tool loop: the model calls tools until it writes an answer.
//
// Small models fail here in a few typical ways, and the engine absorbs each of them so the user always gets an
// answer: a final message with no text (after tools it is asked once more without tools), tool calls written as
// text instead of native calls (they are parsed and executed), reasoning in <think> blocks (stripped), the same
// call repeated in a loop (it is not executed again), and running out of steps or of time (it is asked for the
// answer without tools; if that fails too, the user is told what was done).
package react

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
)

// ErrNoAnswer means the model wrote no answer and no tool changed anything, so there is nothing to tell the user.
var ErrNoAnswer = errors.New("модель не дала ответа")

// ErrIterationLimit is kept for callers that match on it; the engine no longer returns it.
var ErrIterationLimit = ErrNoAnswer

type LLM interface {
	Chat(ctx context.Context, in openrouter.ChatRequest) (openrouter.Message, error)
}

type Engine struct {
	LLM           LLM
	Model         string
	MaxIterations int
	StepTimeout   time.Duration
	Temperature   *float64
	MaxTokens     int
	// ToolTimeout bounds one tool call (default 25s): a hung service must not eat the whole turn.
	ToolTimeout time.Duration
	// MaxToolOutput caps a tool result in runes (default 6000): a huge result drowns a small model.
	MaxToolOutput int
	// FinalReserve is the time kept for the closing answer before the run's deadline (default 30s).
	FinalReserve time.Duration
}

const finalNudge = "Инструменты больше не вызывай. Ответь пользователю сейчас коротко по-русски: что сделано " +
	"или что ты узнал по результатам инструментов выше. Если что-то не получилось — скажи что и почему."

type action struct {
	name string
	err  string
}

const (
	StepModel = "model"
	StepTool  = "tool"
	StepCheck = "check"
)

type Step struct {
	Kind     string
	Name     string
	Input    string
	Output   string
	Thinking string
	Error    string
	Calls    []string
	Started  time.Time
	Took     time.Duration
	Usage    openrouter.Usage
}

type Hooks struct {
	Message func(openrouter.Message)
	Step    func(Step)
	Review  func(draft string, done []string) string
	Shown   func() bool
	Repeats func(text string) bool
}

func (h Hooks) silent(text string) bool {
	if h.Shown == nil || !h.Shown() {
		return false
	}
	return strings.TrimSpace(text) == "" || approved(text) || (h.Repeats != nil && h.Repeats(text))
}

func (h Hooks) step(s Step) {
	if h.Step != nil {
		h.Step(s)
	}
}

type review struct {
	ask   func(string, []string) string
	draft string
}

func (r *review) note(text string, actions []action) string {
	if r.ask == nil {
		return ""
	}
	var done []string
	for _, a := range actions {
		if a.err == "" {
			done = append(done, a.name)
		}
	}
	note := r.ask(text, done)
	r.ask = nil
	if note != "" {
		r.draft = text
	}
	return note
}

var reviewTalkRe = regexp.MustCompile(`(?i)черновик|проверк[аиу] перед отправк|замечани[ея] проверк`)

func (r *review) settle(text string) string {
	if r.draft == "" {
		return text
	}
	if first, rest, found := strings.Cut(strings.TrimSpace(text), "\n"); found && approved(first) {
		text = strings.TrimSpace(rest)
	}
	if approved(text) || (reviewTalkRe.MatchString(text) && !reviewTalkRe.MatchString(r.draft)) {
		return r.draft
	}
	return text
}

var approvals = map[string]bool{
	"готово": true, "отправить": true, "отправляй": true, "можно отправлять": true, "ок": true, "ok": true,
	"всё верно": true, "все верно": true, "верно": true, "done": true, "ready": true,
}

func approved(text string) bool {
	return approvals[strings.ToLower(strings.Trim(text, " \t\r\n.!*`\"«»"))]
}

// Run drives the loop. onMessage sees every message that becomes part of the dialog (the assistant's steps, tool
// results and the final answer), so the caller can store them. The returned text is never empty when err is nil.
func (e *Engine) Run(ctx context.Context, src tools.Source, messages []openrouter.Message, onMessage func(openrouter.Message)) (string, error) {
	return e.RunHooked(ctx, src, messages, Hooks{Message: onMessage})
}

func (e *Engine) RunHooked(ctx context.Context, src tools.Source, messages []openrouter.Message, hooks Hooks) (string, error) {
	msgs := make([]openrouter.Message, len(messages))
	copy(msgs, messages)
	emit := func(m openrouter.Message) {
		if hooks.Message != nil {
			hooks.Message(m)
		}
	}
	check := &review{ask: hooks.Review}

	known := knownTools(ctx, src)
	var defs []openrouter.Tool

	var actions []action
	seen := map[string]string{} // name+args → result, for repeated calls
	for i := 0; i < e.maxIter(); i++ {
		if e.lowOnTime(ctx) {
			break
		}
		defs = src.Definitions(ctx)
		resp, err := e.chat(ctx, msgs, defs, "auto", hooks)
		if err != nil {
			if len(actions) == 0 && check.draft == "" {
				return "", fmt.Errorf("llm chat: %w", err)
			}
			break
		}
		resp = normalize(resp, known, i)
		if len(resp.ToolCalls) == 0 {
			if check.draft == "" && hooks.silent(resp.Content) {
				return "", nil
			}
			if resp.Content != "" {
				if note := check.note(resp.Content, actions); note != "" {
					hooks.step(Step{Kind: StepCheck, Input: resp.Content, Output: note, Started: time.Now()})
					msgs = append(msgs, resp, openrouter.Message{Role: "system", Content: note})
					continue
				}
				resp.Content = check.settle(resp.Content)
				emit(resp)
				return resp.Content, nil
			}
			break
		}
		emit(resp)
		msgs = append(msgs, resp)

		repeated := 0
		for _, tc := range resp.ToolCalls {
			key := tc.Function.Name + "\x00" + canonicalArgs(tc.Function.Arguments)
			out, again := seen[key]
			if again {
				repeated++
				out = "Этот вызов уже выполнен, результат выше. Не повторяй его — переходи к ответу пользователю."
			} else {
				var errText string
				started := time.Now()
				out, errText = e.execute(ctx, src, tc)
				hooks.step(Step{Kind: StepTool, Name: tc.Function.Name, Input: tc.Function.Arguments, Output: out, Error: errText,
					Started: started, Took: time.Since(started)})
				seen[key] = out
				if tools.ActionLabel(tc.Function.Name) != "" || errText != "" {
					actions = append(actions, action{name: tc.Function.Name, err: errText})
				}
			}
			toolMsg := openrouter.Message{Role: "tool", ToolCallID: tc.ID, Content: out}
			emit(toolMsg)
			msgs = append(msgs, toolMsg)
		}
		if repeated == len(resp.ToolCalls) {
			break
		}
	}

	if check.draft != "" {
		emit(openrouter.Message{Role: "assistant", Content: check.draft})
		return check.draft, nil
	}
	if hooks.silent("") {
		return "", nil
	}
	if text := e.finalAnswer(ctx, msgs, defs, known, hooks); text != "" {
		emit(openrouter.Message{Role: "assistant", Content: text})
		return text, nil
	}
	if text := summarize(actions); text != "" {
		emit(openrouter.Message{Role: "assistant", Content: text})
		return text, nil
	}
	return "", ErrNoAnswer
}

type named interface {
	Names(ctx context.Context) []string
}

func knownTools(ctx context.Context, src tools.Source) map[string]bool {
	known := map[string]bool{}
	if all, ok := src.(named); ok {
		for _, name := range all.Names(ctx) {
			known[name] = true
		}
		return known
	}
	for _, d := range src.Definitions(ctx) {
		known[d.Function.Name] = true
	}
	return known
}

func (e *Engine) maxIter() int {
	if e.MaxIterations <= 0 {
		return 8
	}
	return e.MaxIterations
}

func (e *Engine) lowOnTime(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	if !ok {
		return false
	}
	reserve := e.FinalReserve
	if reserve <= 0 {
		reserve = 30 * time.Second
	}
	return time.Until(deadline) < reserve
}

func (e *Engine) chat(ctx context.Context, msgs []openrouter.Message, defs []openrouter.Tool, choice string, hooks Hooks) (openrouter.Message, error) {
	req := openrouter.ChatRequest{
		Model:       e.Model,
		Messages:    msgs,
		Temperature: e.Temperature,
		MaxTokens:   e.MaxTokens,
	}
	if len(defs) > 0 {
		req.Tools = defs
		req.ToolChoice = choice
	}
	timeout := e.StepTimeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	resp, err := e.LLM.Chat(stepCtx, req)
	hooks.step(ModelStep(req, resp, err, started))
	return resp, err
}

func ModelStep(req openrouter.ChatRequest, resp openrouter.Message, err error, started time.Time) Step {
	step := Step{Kind: StepModel, Name: req.Model, Output: resp.Content, Thinking: resp.Reasoning, Usage: resp.Usage, Started: started, Took: time.Since(started)}
	if n := len(req.Messages); n > 0 {
		step.Input = req.Messages[n-1].Content
	}
	if err != nil {
		step.Error = err.Error()
	}
	for _, tc := range resp.ToolCalls {
		step.Calls = append(step.Calls, tc.Function.Name)
	}
	return step
}

// finalAnswer asks the model, with tools off, to answer from what is already in the dialog. It is used when the
// model stopped without text, ran out of steps or of time, or started repeating itself.
func (e *Engine) finalAnswer(ctx context.Context, msgs []openrouter.Message, defs []openrouter.Tool, known map[string]bool, hooks Hooks) string {
	if ctx.Err() != nil {
		return ""
	}
	ask := append(append([]openrouter.Message{}, msgs...), openrouter.Message{Role: "system", Content: finalNudge})
	resp, err := e.chat(ctx, ask, defs, "none", hooks)
	if err != nil {
		// Some providers refuse tool_choice "none"; drop the tools and the tool traffic instead.
		resp, err = e.chat(ctx, plainHistory(ask), nil, "", hooks)
		if err != nil {
			return ""
		}
	}
	resp = normalize(resp, known, -1)
	if len(resp.ToolCalls) > 0 {
		return ""
	}
	return resp.Content
}

// plainHistory turns tool traffic into text, for a request without tools.
func plainHistory(msgs []openrouter.Message) []openrouter.Message {
	out := make([]openrouter.Message, 0, len(msgs))
	for _, m := range msgs {
		switch {
		case m.Role == "tool":
			out = append(out, openrouter.Message{Role: "user", Content: "[результат инструмента]\n" + m.Content})
		case len(m.ToolCalls) > 0:
			var names []string
			for _, tc := range m.ToolCalls {
				names = append(names, tc.Function.Name+" "+tc.Function.Arguments)
			}
			out = append(out, openrouter.Message{Role: "assistant", Content: strings.TrimSpace(m.Content + "\n[вызываю: " + strings.Join(names, "; ") + "]")})
		default:
			out = append(out, openrouter.Message{Role: m.Role, Content: m.Content})
		}
	}
	return out
}

func (e *Engine) execute(ctx context.Context, src tools.Source, tc openrouter.ToolCall) (out, errText string) {
	args := strings.TrimSpace(tc.Function.Arguments)
	if args == "" || args == "null" {
		args = "{}"
	}
	if !json.Valid([]byte(args)) {
		msg := "аргументы не являются JSON-объектом: " + truncate(args, 200)
		return "ошибка инструмента: " + msg, msg
	}
	timeout := e.ToolTimeout
	if timeout <= 0 {
		timeout = 25 * time.Second
	}
	toolCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, handled, err := src.Execute(toolCtx, tc.Function.Name, json.RawMessage(args))
	switch {
	case err != nil:
		if errors.Is(err, context.DeadlineExceeded) || toolCtx.Err() != nil {
			return "ошибка инструмента: сервис не ответил вовремя", "сервис не ответил вовремя"
		}
		return "ошибка инструмента: " + err.Error(), err.Error()
	case !handled:
		return "неизвестный инструмент: " + tc.Function.Name, "неизвестный инструмент"
	case strings.TrimSpace(res) == "":
		return "(пустой результат)", ""
	}
	max := e.MaxToolOutput
	if max <= 0 {
		max = 6000
	}
	return truncate(res, max), ""
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…(обрезано)"
}

func canonicalArgs(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return strings.TrimSpace(raw)
	}
	b, _ := json.Marshal(v) // map keys come out sorted
	return string(b)
}

// summarize tells the user what the tools did when the model could not say it itself.
func summarize(actions []action) string {
	var done, failed []string
	for _, a := range actions {
		label := tools.ActionLabel(a.name)
		if a.err != "" {
			what := label
			if what == "" {
				what = a.name
			}
			failed = append(failed, fmt.Sprintf("%s — %s", what, plainError(a.err)))
			continue
		}
		if label != "" {
			done = append(done, label)
		}
	}
	var b strings.Builder
	if len(done) > 0 {
		b.WriteString("Готово: " + strings.Join(dedupe(done), ", ") + ".")
	}
	if len(failed) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Не получилось: " + strings.Join(dedupe(failed), "; ") + ".")
	}
	return b.String()
}

// plainError keeps the human part of a tool error: no URLs, dial errors or response dumps.
func plainError(e string) string {
	e = strings.TrimPrefix(e, "ошибка инструмента: ")
	if i := strings.Index(e, "недоступен"); i >= 0 {
		return e[:i+len("недоступен")]
	}
	for _, cut := range []string{": Post ", ": Get ", ": dial ", ": http", " http://", " https://", "{"} {
		if i := strings.Index(e, cut); i > 0 {
			e = e[:i]
		}
	}
	if r := []rune(e); len(r) > 160 {
		e = string(r[:160]) + "…"
	}
	return strings.TrimSpace(e)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

var thinkRe = regexp.MustCompile(`(?s)<think(?:ing)?>.*?</think(?:ing)?>`)
var toolTagRe = regexp.MustCompile(`(?s)</?tool_calls?>|\[TOOL_CALLS\]|<\|tool_call\|>|<\|/tool_call\|>`)

// normalize cleans a model message: drops reasoning blocks and, when the model wrote tool calls as text, turns
// them into native calls of known tools. step makes the ids of such calls unique within the run.
func normalize(m openrouter.Message, known map[string]bool, step int) openrouter.Message {
	content := thinkRe.ReplaceAllString(m.Content, "")
	if i := strings.Index(content, "</think>"); i >= 0 { // an opening tag the provider cut off
		content = content[i+len("</think>"):]
	}
	m.Content = strings.TrimSpace(content)
	for i := range m.ToolCalls {
		if m.ToolCalls[i].Type == "" {
			m.ToolCalls[i].Type = "function"
		}
		if m.ToolCalls[i].ID == "" {
			m.ToolCalls[i].ID = fmt.Sprintf("call_%d_%d", step, i)
		}
	}
	if len(m.ToolCalls) == 0 && m.Content == "" && !m.CutOff() && strings.TrimSpace(m.Reasoning) != "" {
		// Some gateways (AI Gateway with reasoning models) return the whole output, answer and all, as
		// "reasoning" with an empty content. Recover a tool call from it, or else the answer.
		r := thinkRe.ReplaceAllString(m.Reasoning, "")
		if calls, _ := textToolCalls(r, known); len(calls) > 0 {
			for i := range calls {
				calls[i].ID = fmt.Sprintf("rsn_%d_%d", step, i)
			}
			m.ToolCalls = calls
			return m
		}
		m.Content = openrouter.AnswerFromReasoning(r)
		return m
	}
	if len(m.ToolCalls) > 0 || m.Content == "" {
		return m
	}
	calls, rest := textToolCalls(m.Content, known)
	if len(calls) == 0 {
		return m
	}
	for i := range calls {
		calls[i].ID = fmt.Sprintf("txt_%d_%d", step, i)
	}
	m.ToolCalls = calls
	m.Content = rest
	return m
}

// textToolCalls finds tool calls a model wrote into its text, in the shapes small models use:
// {"name": "...", "arguments": {...}} (also "parameters" or "args"), alone, in a code block, inside <tool_call>
// tags, or as a list of such objects. Only names of known tools count, so ordinary JSON in an answer stays text.
func textToolCalls(content string, known map[string]bool) ([]openrouter.ToolCall, string) {
	var calls []openrouter.ToolCall
	var spans [][2]int
	for i := 0; i < len(content); i++ {
		if content[i] != '{' && content[i] != '[' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(content[i:]))
		var v any
		if dec.Decode(&v) != nil {
			continue
		}
		end := i + int(dec.InputOffset())
		found := callsFrom(v, known)
		if len(found) == 0 {
			continue
		}
		calls = append(calls, found...)
		spans = append(spans, [2]int{i, end})
		i = end - 1
	}
	if len(calls) == 0 {
		return nil, content
	}
	var rest strings.Builder
	prev := 0
	for _, sp := range spans {
		rest.WriteString(content[prev:sp[0]])
		prev = sp[1]
	}
	rest.WriteString(content[prev:])
	text := toolTagRe.ReplaceAllString(rest.String(), "")
	text = strings.NewReplacer("```json", "", "```", "").Replace(text)
	return calls, strings.TrimSpace(text)
}

func callsFrom(v any, known map[string]bool) []openrouter.ToolCall {
	switch x := v.(type) {
	case []any:
		var out []openrouter.ToolCall
		for _, item := range x {
			out = append(out, callsFrom(item, known)...)
		}
		return out
	case map[string]any:
		if fn, ok := x["function"].(map[string]any); ok {
			return callsFrom(fn, known)
		}
		name, _ := x["name"].(string)
		if !known[name] {
			return nil
		}
		var args any = map[string]any{}
		for _, k := range []string{"arguments", "parameters", "args", "input"} {
			if a, ok := x[k]; ok && a != nil {
				args = a
				break
			}
		}
		if s, ok := args.(string); ok { // arguments as a JSON string
			var parsed any
			if json.Unmarshal([]byte(s), &parsed) == nil {
				args = parsed
			}
		}
		raw, _ := json.Marshal(args)
		return []openrouter.ToolCall{{Type: "function", Function: openrouter.ToolCallFunction{Name: name, Arguments: string(raw)}}}
	}
	return nil
}
