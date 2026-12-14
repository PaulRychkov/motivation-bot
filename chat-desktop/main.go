package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

const instanceUnique = "activization-motivator-chat"

func main() {
	shareForeground()
	app := NewApp(loadConfig(programDir()))
	err := wails.Run(&options.App{
		Title:            "Чат",
		Width:            1100,
		Height:           820,
		MinWidth:         380,
		MinHeight:        520,
		BackgroundColour: &options.RGBA{R: 248, G: 250, B: 252, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.Startup,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               instanceUnique,
			OnSecondInstanceLaunch: app.secondLaunch,
		},
		Bind: []any{app},
	})
	if err != nil {
		log.Fatal(err)
	}
}
