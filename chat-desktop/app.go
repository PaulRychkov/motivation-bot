package main

import (
	"context"
	"net/url"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx  context.Context
	cfg  config
	page *pageWatch
}

func NewApp(cfg config) *App {
	return &App{cfg: cfg, page: newPageWatch(time.Now())}
}

func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	go a.watchPage(ctx)
}

func (a *App) Address() string { return a.cfg.address }

func (a *App) Token() string { return a.cfg.token }

func (a *App) OpenLink(link string) {
	if webLink(link) {
		runtime.BrowserOpenURL(a.ctx, link)
	}
}

func webLink(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (a *App) secondLaunch(options.SecondInstanceData) {
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
	activateWindow()
}
