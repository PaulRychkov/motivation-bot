package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"go.uber.org/zap"

	"github.com/PaulRychkov/motivation-bot/internal/bootstrap"
	"github.com/PaulRychkov/motivation-bot/internal/chat"
	"github.com/PaulRychkov/motivation-bot/internal/config"
	"github.com/PaulRychkov/motivation-bot/internal/contracts"
	"github.com/PaulRychkov/motivation-bot/internal/core/models"
	"github.com/PaulRychkov/motivation-bot/internal/kafkax"
	"github.com/PaulRychkov/motivation-bot/internal/logger"
)

//go:embed all:webdist
var web embed.FS

const eventsGroup = "bot-chat-group"

func main() {
	cfg := config.Load()
	log, err := logger.New("chat-service")
	if err != nil {
		fmt.Fprintln(os.Stderr, "logger:", err)
		os.Exit(1)
	}
	defer log.Sync()
	if cfg.ChatChatID == 0 || cfg.ChatToken == "" {
		log.Fatal("нужны BOT_CHAT_CHAT_ID (чей это чат) и BOT_CHAT_TOKEN (ключ доступа)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	prod, err := bootstrap.Producer(ctx, cfg.KafkaBrokers, log)
	if err != nil {
		log.Fatal("kafka producer", zap.Error(err))
	}
	defer prod.Close()

	hub := chat.NewHub()
	consumer, err := bootstrap.Consumer(ctx, cfg.KafkaBrokers, eventsGroup, []string{kafkax.TopicChatEvents},
		func(_ context.Context, _ string, _, value []byte) error {
			var ev models.ChatEvent
			if json.Unmarshal(value, &ev) == nil && ev.ChatID == cfg.ChatChatID {
				hub.Publish(value)
			}
			return nil
		}, log)
	if err != nil {
		log.Fatal("kafka consumer", zap.Error(err))
	}
	defer consumer.Close()
	go consumer.Run(ctx)

	pages, err := fs.Sub(web, "webdist")
	if err != nil {
		log.Fatal("страницы чата", zap.Error(err))
	}
	server := &chat.Server{
		Core: cfg.CoreURL, ChatID: cfg.ChatChatID, Token: cfg.ChatToken, Web: pages, Hub: hub, Log: log, HTTP: &http.Client{},
		Origins: []string{"http://wails.localhost", "wails://wails"},
		Send: func(upd contracts.TgUpdate) error {
			b, err := json.Marshal(upd)
			if err != nil {
				return err
			}
			return prod.Send(kafkax.TopicTgUpdates, fmt.Sprint(upd.ChatID), b)
		},
	}
	srv := &http.Server{Addr: fmt.Sprintf(":%d", cfg.ChatPort), Handler: server.Router(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info("чат запущен", zap.Int("port", cfg.ChatPort))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server", zap.Error(err))
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("остановка чата")
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}
