package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"time"
	_ "time/tzdata"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/activity"
	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/engine"
	"github.com/PaulRychkov/pomodoro/internal/handler"
	"github.com/PaulRychkov/pomodoro/internal/localdb"
	"github.com/PaulRychkov/pomodoro/internal/models"
	"github.com/PaulRychkov/pomodoro/internal/plan"
	"github.com/PaulRychkov/pomodoro/internal/store"
	"github.com/PaulRychkov/pomodoro/internal/tasksclient"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18090", "listen address")
	path := flag.String("db", "", "working copy of pomodoro.db")
	tasks := flag.String("tasks", "", "tasks backend of the stand")
	tz := flag.String("tz", "Asia/Qyzylorda", "time zone")
	flag.Parse()

	logCfg := zap.NewProductionConfig()
	logCfg.Level = zap.NewAtomicLevelAt(zap.WarnLevel)
	log, err := logCfg.Build()
	if err != nil {
		os.Exit(1)
	}
	loc, err := time.LoadLocation(*tz)
	if err != nil {
		log.Fatal("tz", zap.Error(err))
	}
	time.Local = loc

	db, err := localdb.Open(*path)
	if err != nil {
		log.Fatal("db", zap.Error(err))
	}
	ctx := context.Background()
	st := store.NewWithDB(db)
	eng := engine.New(st, engine.SystemClock())
	calendar := &days.Calendar{DB: db}
	eng.SetDays(calendar)
	if err := eng.InitAfterRestart(ctx); err != nil {
		log.Fatal("engine", zap.Error(err))
	}
	planning := &plan.Service{
		Store:     st,
		Tasks:     tasksclient.New(*tasks, "tasks"),
		Settings:  eng.Settings,
		Completed: func() int { return eng.Snapshot().CompletedToday },
		Focus:     eng,
		Days:      calendar,
	}
	eng.SetDurationProvider(planning.SlotDurations)
	eng.SetBlocksProvider(planning.Blocks)
	eng.SetDayTotalProvider(planning.DayTotal)
	refresh := func() {
		if _, err := planning.Day(ctx, false); err != nil {
			log.Warn("plan", zap.Error(err))
		}
	}
	eng.SetNotifier(func(state engine.State, reason string) {
		switch reason {
		case "completed":
			focusDone := state.NextPhase != engine.PhaseFocus
			go func() {
				if focusDone {
					if _, _, err := planning.HandleFocusCompleted(ctx); err != nil {
						log.Warn("completed", zap.Error(err))
					}
				}
				refresh()
			}()
		case "started":
			go func() {
				if err := planning.LinkActive(ctx); err != nil {
					log.Warn("link", zap.Error(err))
				}
				refresh()
			}()
		case "day_rolled", "stopped":
			go refresh()
		}
	})
	refresh()
	go eng.Run(ctx)

	segments := activity.GormStore{DB: db}
	reports := &activity.Service{Store: segments, Visits: browserhistory.GormStore{DB: db}, Days: calendar}
	api := handler.New(eng, st, planning, log).WithActivity(reports).Router()

	gin.SetMode(gin.ReleaseMode)
	exchange := gin.New()
	exchange.PUT("/api/v1/activity/offline", handler.ActivityOffline(segments))
	exchange.PUT("/api/v1/days", handler.DayStarts(func(ctx context.Context, starts []models.DayStart) (int, error) {
		defer calendar.Forget()
		return days.Save(ctx, db, starts)
	}))

	mux := http.NewServeMux()
	mux.Handle("PUT /api/v1/activity/offline", exchange)
	mux.Handle("PUT /api/v1/days", exchange)
	mux.Handle("/", api)
	server := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		log.Fatal("listen", zap.Error(err))
	}
}
