package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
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
	"github.com/PaulRychkov/motivation-bot/internal/core/app"
	"github.com/PaulRychkov/motivation-bot/internal/core/handler"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/portion"
	"github.com/PaulRychkov/motivation-bot/internal/sqlitemigrate"
	migrationssqlite "github.com/PaulRychkov/motivation-bot/migrations_sqlite"
)

const busQueue = 4096

type envelope struct {
	topic string
	key   string
	value []byte
}

type consumer struct {
	topics []string
	handle func(context.Context, string, []byte, []byte) error
	queue  chan envelope
}

type bus struct {
	mu        sync.Mutex
	consumers []*consumer
	waiting   int
	failures  []error
	tap       func(topic string, value []byte)
}

func (b *bus) subscribe(ctx context.Context, handle func(context.Context, string, []byte, []byte) error, topics ...string) {
	c := &consumer{topics: topics, handle: handle, queue: make(chan envelope, busQueue)}
	b.consumers = append(b.consumers, c)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-c.queue:
				err := c.handle(ctx, e.topic, []byte(e.key), e.value)
				b.mu.Lock()
				b.waiting--
				if err != nil {
					b.failures = append(b.failures, fmt.Errorf("%s: %w", e.topic, err))
				}
				b.mu.Unlock()
			}
		}
	}()
}

func (b *bus) Send(topic, key string, value []byte) error {
	b.mu.Lock()
	tap := b.tap
	b.mu.Unlock()
	if tap != nil {
		tap(topic, value)
	}
	for _, c := range b.consumers {
		if !slices.Contains(c.topics, topic) {
			continue
		}
		b.mu.Lock()
		b.waiting++
		b.mu.Unlock()
		c.queue <- envelope{topic: topic, key: key, value: bytes.Clone(value)}
	}
	return nil
}

func (b *bus) listen(tap func(topic string, value []byte)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tap = tap
}

func (b *bus) pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.waiting
}

func (b *bus) takeFailures() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	err := errors.Join(b.failures...)
	b.failures = nil
	return err
}

type stand struct {
	bus    *bus
	db     *gorm.DB
	app    *app.App
	core   *httptest.Server
	agent  *run.Service
	client *coreclient.Client
	stop   context.CancelFunc
}

func openCore(path string) (*gorm.DB, error) {
	dsn := "file:" + filepath.ToSlash(path) + "?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(gormlite.Open(dsn), &gorm.Config{
		TranslateError: true,
		Logger:         gormlogger.Default.LogMode(gormlogger.Silent),
		NowFunc:        func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	return db, sqlitemigrate.Up(sqlDB, migrationssqlite.FS)
}

func newStand(job Job, dir string, log *zap.Logger) (*stand, error) {
	cfg := config.Load()
	cfg.TasksURL, cfg.PomodoroURL, cfg.PomodoroReportURL = job.TasksURL, job.PomodoroURL, job.PomodoroURL
	cfg.PomodoroReportKey, cfg.TasksMCPURL, cfg.PomodoroMCPURL, cfg.StudyURL = "", "", "", ""
	cfg.DefaultTimezone = zoneName
	cfg.PromptDir = filepath.Join(dir, "no-prompts")

	db, err := openCore(job.CoreDB)
	if err != nil {
		return nil, fmt.Errorf("копия базы бота: %w", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	s := &stand{bus: &bus{}, db: db, stop: stop}

	a := app.New(db, s.bus, cfg, log)
	s.app, s.core = a, httptest.NewServer(handler.New(a, log, ""))
	cfg.CoreURL = s.core.URL

	llm := openrouter.New("stand", job.GatewayURL+"/v1")
	llm.ReasoningEffort, llm.Interchangeable = cfg.LLMReasoningEffort, cfg.DialogModels()
	store := prompts.New(cfg.PromptDir, bot.PromptsFS, run.Fallbacks)
	library, err := skills.Load(bot.SkillsFS)
	if err != nil {
		return nil, fmt.Errorf("скиллы: %w", err)
	}
	knowledge, err := tools.LoadKnowledge(bot.KnowledgeFS)
	if err != nil {
		return nil, fmt.Errorf("база знаний: %w", err)
	}
	core := coreclient.New(cfg.CoreURL)
	portions, err := portion.DefaultTables()
	if err != nil {
		return nil, fmt.Errorf("база блюд: %w", err)
	}
	engine := &react.Engine{
		LLM:           llm,
		Model:         cfg.LLMModel,
		MaxIterations: cfg.ReactMaxIter,
		StepTimeout:   time.Duration(cfg.LLMTimeoutSec) * time.Second,
		Temperature:   openrouter.Float(0.3),
		MaxTokens:     cfg.LLMMaxTokens,
	}
	s.agent = &run.Service{
		Cfg:     cfg,
		Log:     log,
		Core:    core,
		Prod:    s.bus,
		Engine:  engine,
		LLM:     llm,
		Prompts: store,
		Skills:  library,

		Knowledge: knowledge,
		Research:  tools.NewResearch(""),
		Brands:    &brand.Finder{LLM: llm, Model: cmp.Or(cfg.LLMHelperModel, cfg.LLMModel), Weigher: cfg.LLMModel, Core: core, Generic: portions.Generic, Log: log},

		TasksBase:    tools.RestBase(cfg.TasksMCPURL, cfg.TasksURL),
		PomodoroBase: tools.RestBase(cfg.PomodoroMCPURL, cfg.PomodoroURL),
	}
	s.client = core

	s.bus.subscribe(ctx, s.agent.HandleMessage, kafkax.TopicTgUpdates, kafkax.TopicAgentRequests)
	s.bus.subscribe(ctx, a.HandleKafka, kafkax.TopicTasksEvents, kafkax.TopicPomodoroEvents, kafkax.TopicPhoneEvents,
		kafkax.TopicAgentResponses, kafkax.TopicTgSent, kafkax.TopicTgUpdates)
	return s, nil
}

func (s *stand) settle(ctx context.Context) error {
	for {
		for s.bus.pending() > 0 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("бот не закончил за отведённое время: %w", ctx.Err())
			case <-time.After(20 * time.Millisecond):
			}
		}
		if err := s.agent.Flush(ctx); err != nil {
			return fmt.Errorf("бот не закончил за отведённое время: %w", err)
		}
		if s.bus.pending() == 0 {
			return s.bus.takeFailures()
		}
	}
}

func (s *stand) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = s.agent.Close(ctx)
	s.stop()
	s.core.Close()
	if sqlDB, err := s.db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
