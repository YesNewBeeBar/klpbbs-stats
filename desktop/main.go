package main

import (
	"embed"

	"github.com/energye/systray"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/tray.ico
var trayIcon []byte

func main() {
	app := NewApp()
	systray.Register(app.trayReady, app.trayExit)

	err := wails.Run(&options.App{
		Title:             "苦力怕论坛数据统计",
		Width:             1320,
		Height:            860,
		MinWidth:          1080,
		MinHeight:         720,
		HideWindowOnClose: true,
		BackgroundColour:  &options.RGBA{R: 15, G: 23, B: 42, A: 1},
		AssetServer:       &assetserver.Options{Assets: assets},
		OnStartup:         app.startup,
		OnShutdown:        app.shutdown,
		Bind:              []interface{}{app},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
