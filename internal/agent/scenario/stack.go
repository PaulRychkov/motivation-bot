// Package scenario drives the bot's real dialog loop with Russian user messages against real tasks and pomodoro
// services and checks what happened: which tools ran, what changed in the services, what the user was told.
//
// The services are separate programs (the tasks backend with SQLite and the pomodoro uitest-server, which is the
// real pomodoro engine with a fake clock). Start them with Launch, or point the stack at running instances. The
// stack runs the bot's core in-process on a temporary SQLite database and the agent with a pluggable model: the
// real model through the gateway, or Ideal, a scripted model that makes the calls a good model would make.
package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ncruces/go-sqlite3/gormlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	bot "github.com/PaulRychkov/motivation-bot"
	"github.com/PaulRychkov/motivation-bot/internal/agent/brand"
	"github.com/PaulRychkov/motivation-bot/internal/agent/coreclient"
	"github.com/PaulRychkov/motivation-bot/internal/agent/openrouter"
	"github.com/PaulRychkov/motivation-bot/internal/agent/prompts"
	"github.com/PaulRychkov/motivation-bot/internal/agent/react"
	"github.com/PaulRychkov/motivation-bot/internal/agent/run"
	"github.com/PaulRychkov/motivation-bot/internal/agent/skills"
	"github.com/PaulRychkov/motivation-bot/internal/agent/tools"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/app"
	"github.com/PaulRychkov/motivation-bot/internal/core/handler"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/core/pomoclient"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
	"github.com/PaulRychkov/motivation-bot/internal/sqlitemigrate"
	migrationssqlite "github.com/PaulRychkov/motivation-bot/migrations_sqlite"
)

// Timezone is the user's time zone in every scenario; the tasks backend should run in it too.
const Timezone = "Europe/Moscow"

// nowhere refuses connections at once: the scenarios must never reach the live bus or the live pomodoro.
const nowhere = "127.0.0.1:1"

// Options configure a Stack.
type Options struct {
	TasksURL    string    // tasks backend, e.g. http://127.0.0.1:18081 (its data is wiped by Reset)
	PomodoroURL string    // pomodoro uitest-server, e.g. http://127.0.0.1:18082
	LLM         react.LLM // the model
	Model       string
	Log         *zap.Logger
	// StepTimeout bounds one model call (default 60s).
	StepTimeout time.Duration
}

// Stack is the bot wired to the services: core in-process, the agent service and a recorder of what it sent.
type Stack struct {
	Env
	svc      *run.Service
	llm      *recorder
	out      *outbox
	core     *httptest.Server
	coreDB   *gorm.DB
	chatSeq  int64
	chatID   int64
	tmp      string
	coreCli  *coreclient.Client
	app      *app.App
	dialogMu sync.Mutex
}

// NewStack starts core and the agent against the services in opts. Close it when done.
func NewStack(opts Options) (*Stack, error) {
	log := opts.Log
	if log == nil {
		log = zap.NewNop()
	}
	tmp, err := os.MkdirTemp("", "bot-scenario-*")
	if err != nil {
		return nil, err
	}
	cfg := config.Load()
	cfg.TasksURL = strings.TrimRight(opts.TasksURL, "/")
	cfg.PomodoroURL = strings.TrimRight(opts.PomodoroURL, "/")
	cfg.PomodoroReportURL, cfg.PomodoroReportKey = "http://"+nowhere, ""
	cfg.TasksMCPURL, cfg.PomodoroMCPURL = "", ""
	cfg.DefaultTimezone = Timezone
	cfg.LLMModel = opts.Model
	cfg.PromptDir = filepath.Join(tmp, "no-prompts") // the embedded prompts, not a stale directory on disk

	db, err := openCoreDB(filepath.Join(tmp, "bot.db"))
	if err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	out := &outbox{}
	a := app.New(db, out, cfg, log)
	core := httptest.NewServer(handler.New(a, log, ""))
	cfg.CoreURL = core.URL

	library, err := skills.Load(bot.SkillsFS)
	if err != nil {
		return nil, err
	}
	knowledge, err := tools.LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		return nil, err
	}
	rec := &recorder{inner: opts.LLM, results: map[string]string{}}
	step := opts.StepTimeout
	if step <= 0 {
		step = 60 * time.Second
	}
	coreCli := coreclient.New(core.URL)
	svc := &run.Service{
		Cfg:  cfg,
		Log:  log,
		Core: coreCli,
		Prod: out,
		Engine: &react.Engine{
			LLM:           rec,
			Model:         opts.Model,
			MaxIterations: 8,
			StepTimeout:   step,
			Temperature:   openrouter.Float(0.3),
			MaxTokens:     cfg.LLMMaxTokens,
		},
		LLM:          rec,
		Prompts:      prompts.New(cfg.PromptDir, bot.PromptsFS, run.Fallbacks),
		Skills:       library,
		Knowledge:    knowledge,
		Research:     tools.NewResearch(""),
		TasksBase:    cfg.TasksURL,
		PomodoroBase: cfg.PomodoroURL,
	}
	if opts.LLM != nil {
		tables, err := portion.DefaultTables()
		if err != nil {
			return nil, err
		}
		svc.Brands = &brand.Finder{LLM: rec, Model: opts.Model, Core: coreCli, Generic: tables.Generic, Log: log}
	}
	loc, _ := time.LoadLocation(Timezone)
	s := &Stack{
		Env: Env{Tasks: cfg.TasksURL, Pomodoro: cfg.PomodoroURL, Loc: loc, http: &http.Client{Timeout: 20 * time.Second}},
		svc: svc, llm: rec, out: out, core: core, coreDB: db, tmp: tmp, coreCli: coreCli, app: a,
	}
	return s, nil
}

func openCoreDB(path string) (*gorm.DB, error) {
	dsn := "file:" + filepath.ToSlash(path) + "?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(gormlite.Open(dsn), &gorm.Config{
		TranslateError: true,
		Logger:         gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc:        func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, fmt.Errorf("open core db: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if err := sqlitemigrate.Up(sqlDB, migrationssqlite.FS); err != nil {
		return nil, fmt.Errorf("migrate core db: %w", err)
	}
	return db, nil
}

// Close stops core and removes its database.
func (s *Stack) Close() {
	flushed, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = s.svc.Close(flushed)
	s.core.Close()
	if sqlDB, err := s.coreDB.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = os.RemoveAll(s.tmp)
}

// Begin starts a fresh conversation (a new chat with its own profile and history) on a freshly seeded day.
func (s *Stack) Begin(ctx context.Context, setup func(context.Context, *Env) error) error {
	s.chatID = atomic.AddInt64(&s.chatSeq, 1)
	s.svc.Now = nil
	if err := s.Reset(ctx); err != nil {
		return err
	}
	if setup != nil {
		return setup(ctx, &s.Env)
	}
	return nil
}

// SetPomodoroDown makes the pomodoro app unreachable for the bot (core and agent), or reachable again.
func (s *Stack) SetPomodoroDown(down bool) {
	url := s.Pomodoro
	if down {
		url = "http://" + nowhere
	}
	s.svc.PomodoroBase = url
	s.app.Pomo = pomoclient.New(url)
}

// Profile is the bot's profile of the current chat, as stored in core.
func (s *Stack) Profile(ctx context.Context) (Obj, error) {
	var out Obj
	err := s.Do(ctx, http.MethodPost, s.core.URL+"/internal/v1/profiles/ensure", Obj{"chat_id": s.chatID}, &out)
	if err != nil {
		return nil, err
	}
	p, _ := out["profile"].(map[string]any)
	if p == nil {
		return nil, fmt.Errorf("в ответе core нет профиля")
	}
	return p, nil
}

// EventRun is what the bot recorded about a timed event of the current chat.
func (s *Stack) EventRun(ctx context.Context, title string) (models.EventRun, error) {
	var run models.EventRun
	err := s.coreDB.WithContext(ctx).Where("chat_id = ? AND task_id = ?", s.chatID, s.IDs[title]).First(&run).Error
	if err != nil {
		return run, fmt.Errorf("про «%s» ничего не записано: %w", title, err)
	}
	return run, nil
}

// SetLLM swaps the model, e.g. the scripted one per scenario.
func (s *Stack) SetLLM(l react.LLM) { s.llm.set(l) }

// Turn is what one user message led to.
type Turn struct {
	Say     string
	Reply   string
	Posted  string
	Calls   []Call
	Order   models.Order
	Elapsed time.Duration
	Steps   []models.AgentStep
	Err     error
}

// Call is one tool call of a turn with its result.
type Call struct {
	Name   string
	Args   map[string]any
	Result string
}

func (c Call) shown() string {
	args, _ := json.Marshal(c.Args)
	return c.Name + truncate(string(args), 300) + " → " + oneLine(c.Result, 200)
}

// Failed reports whether the tool returned an error.
func (c Call) Failed() bool {
	return strings.HasPrefix(c.Result, "ошибка инструмента") || strings.HasPrefix(c.Result, "неизвестный инструмент")
}

// Say sends the user's message through the agent exactly as telegram-service would and waits for the reply.
func (s *Stack) Say(ctx context.Context, text string) Turn {
	s.dialogMu.Lock()
	defer s.dialogMu.Unlock()
	s.llm.reset()
	s.out.reset()
	upd := contracts.TgUpdate{UpdateID: time.Now().UnixNano(), ChatID: s.chatID, MessageID: time.Now().UnixNano() % 1e9, Text: text, Date: time.Now()}
	raw, _ := json.Marshal(upd)
	start := time.Now()
	err := s.svc.HandleMessage(ctx, kafkax.TopicTgUpdates, nil, raw)
	if err == nil {
		err = s.svc.Flush(ctx)
	}
	t := Turn{Say: text, Elapsed: time.Since(start), Err: err}
	t.Reply = s.out.text(s.chatID)
	t.Posted = s.out.posted(s.chatID)
	t.Calls = s.llm.calls()
	s.coreDB.WithContext(ctx).Order("created_at DESC").Limit(1).Find(&t.Order)
	s.coreDB.WithContext(ctx).Where("started_at >= ?", start.UTC()).Order("started_at").Find(&t.Steps)
	return t
}

// outbox is the bus: it keeps what the agent sent to the chat.
type outbox struct {
	mu   sync.Mutex
	msgs []contracts.TgOutgoing
}

func (o *outbox) Send(topic, _ string, value []byte) error {
	if topic != kafkax.TopicTgOutgoing {
		return nil
	}
	var m contracts.TgOutgoing
	if json.Unmarshal(value, &m) == nil && m.Text != "" {
		o.mu.Lock()
		o.msgs = append(o.msgs, m)
		o.mu.Unlock()
	}
	return nil
}

func (o *outbox) reset() { o.mu.Lock(); o.msgs = nil; o.mu.Unlock() }

func (o *outbox) text(chatID int64) string {
	return o.joined(func(m contracts.TgOutgoing) bool { return m.ChatID == chatID })
}

func (o *outbox) posted(chatID int64) string {
	return o.joined(func(m contracts.TgOutgoing) bool { return m.ChatID == chatID && m.EditMessageID == 0 })
}

func (o *outbox) joined(keep func(contracts.TgOutgoing) bool) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	var parts []string
	for _, m := range o.msgs {
		if keep(m) {
			parts = append(parts, m.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// recorder passes requests to the model and keeps the tool traffic of the turn.
type recorder struct {
	mu      sync.Mutex
	inner   react.LLM
	asked   []openrouter.ToolCall
	results map[string]string
}

func (r *recorder) set(l react.LLM) { r.mu.Lock(); r.inner = l; r.mu.Unlock() }
func (r *recorder) reset()          { r.mu.Lock(); r.asked, r.results = nil, map[string]string{}; r.mu.Unlock() }

func (r *recorder) Chat(ctx context.Context, in openrouter.ChatRequest) (openrouter.Message, error) {
	r.mu.Lock()
	inner := r.inner
	r.note(in.Messages)
	r.mu.Unlock()
	return inner.Chat(ctx, in)
}

func (r *recorder) note(msgs []openrouter.Message) {
	known := map[string]bool{}
	for _, c := range r.asked {
		known[c.ID] = true
	}
	for _, m := range msgs {
		for _, c := range m.ToolCalls {
			if !known[c.ID] {
				known[c.ID] = true
				r.asked = append(r.asked, c)
			}
		}
		if m.Role == "tool" {
			r.results[m.ToolCallID] = m.Content
		}
	}
}

// calls lists the tool calls of the turn with their results.
func (r *recorder) calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Call
	for _, c := range r.asked {
		result, executed := r.results[c.ID]
		if !executed {
			continue
		}
		args := map[string]any{}
		_ = json.Unmarshal([]byte(c.Function.Arguments), &args)
		if args == nil {
			args = map[string]any{}
		}
		out = append(out, Call{Name: c.Function.Name, Args: args, Result: result})
	}
	return out
}

// Env talks to the services directly: seeding the day and checking what the bot changed.
type Env struct {
	Tasks    string
	Pomodoro string
	Loc      *time.Location
	http     *http.Client
	// IDs maps the titles of the seeded tasks to their ids.
	IDs map[string]string
}

// Today is the user's date.
func (e *Env) Today() string { return time.Now().In(e.Loc).Format("2006-01-02") }

// Tomorrow is the user's next date.
func (e *Env) Tomorrow() string { return time.Now().In(e.Loc).AddDate(0, 0, 1).Format("2006-01-02") }

// Do sends a JSON request to base+path and decodes the JSON answer into out (if not nil).
func (e *Env) Do(ctx context.Context, method, url string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %d %s", method, url, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// Obj is a JSON object from a service.
type Obj = map[string]any

// TaskList is every task rule.
func (e *Env) TaskList(ctx context.Context) ([]Obj, error) {
	var out []Obj
	err := e.Do(ctx, http.MethodGet, e.Tasks+"/api/v1/tasks", nil, &out)
	return out, err
}

// Task finds a rule by exact title (case-insensitive).
func (e *Env) Task(ctx context.Context, title string) (Obj, error) {
	all, err := e.TaskList(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		if strings.EqualFold(Str(t["title"]), title) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("задачи «%s» нет", title)
}

// FindTask finds a rule whose title contains the part (case-insensitive).
func (e *Env) FindTask(ctx context.Context, part string) (Obj, error) {
	all, err := e.TaskList(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		if strings.Contains(strings.ToLower(Str(t["title"])), strings.ToLower(part)) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("задачи со словом «%s» нет", part)
}

// Occurrence is the day's occurrence of a seeded task.
func (e *Env) Occurrence(ctx context.Context, title, date string) (Obj, error) {
	id := e.IDs[title]
	if id == "" {
		t, err := e.Task(ctx, title)
		if err != nil {
			return nil, err
		}
		id = Str(t["id"])
	}
	var out []Obj
	if err := e.Do(ctx, http.MethodGet, e.Tasks+"/api/v1/occurrences?from="+date+"&to="+date+"&task_id="+id, nil, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("у «%s» нет дня %s", title, date)
	}
	return out[0], nil
}

// PomoState is the timer state.
func (e *Env) PomoState(ctx context.Context) (Obj, error) {
	var out Obj
	err := e.Do(ctx, http.MethodGet, e.Pomodoro+"/api/v1/state", nil, &out)
	return out, err
}

// PomoSettings are the timer settings.
func (e *Env) PomoSettings(ctx context.Context) (Obj, error) {
	var out Obj
	err := e.Do(ctx, http.MethodGet, e.Pomodoro+"/api/v1/settings", nil, &out)
	return out, err
}

// PomoPlan is the day plan of the timer.
func (e *Env) PomoPlan(ctx context.Context) ([]Obj, error) {
	var out []Obj
	err := e.Do(ctx, http.MethodGet, e.Pomodoro+"/api/v1/rpc/day-plan", nil, &out)
	return out, err
}

// Str reads a JSON string value ("" if absent).
func Str(v any) string {
	s, _ := v.(string)
	return s
}

// Num reads a JSON number value (-1 if absent).
func Num(v any) float64 {
	n, ok := v.(float64)
	if !ok {
		return -1
	}
	return n
}
