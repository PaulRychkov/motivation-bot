package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	windowLog      = "window.log"
	windowLogLimit = 1 << 20
)

type appendedFile string

func (f appendedFile) Write(b []byte) (int, error) {
	file, err := os.OpenFile(string(f), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	return file.Write(b)
}

func keepLog(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	path := filepath.Join(dir, windowLog)
	if info, err := os.Stat(path); err == nil && info.Size() > windowLogLimit {
		_ = os.Rename(path, path+".old")
	}
	log.SetOutput(appendedFile(path))
}

func (a *App) PageSeen(state string, elements int) {
	if report, first := a.page.seen(time.Now(), state, elements); first {
		log.Printf("the page is drawn: %s", report)
	}
}

func (a *App) domReady(context.Context) {
	a.page.documentLoaded(time.Now())
}

func (a *App) watchPage(ctx context.Context) {
	a.page.watch(ctx, pageCheckEvery,
		func() { runtime.WindowExecJS(ctx, pageProbe) },
		func(report string) {
			log.Printf("the page has not loaded, loading it again: %s", report)
			runtime.WindowReloadApp(ctx)
		})
}
