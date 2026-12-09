package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"github.com/orbix-deploy/orbix-deploy/pkg/client"
)

//go:embed all:frontend/dist
var assets embed.FS

func writeDesktopLog(msg string) {
	dir, err := client.DefaultDataDir()
	if err != nil {
		return
	}
	logDir := filepath.Join(dir, "logs")
	_ = os.MkdirAll(logDir, 0o750)
	f, err := os.OpenFile(filepath.Join(logDir, "orbix-desktop.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), msg)
}

func main() {
	writeDesktopLog("starting orbix-desktop")
	app := NewDesktopApp()

	err := wails.Run(&options.App{
		Title:       "Orbix Deploy",
		Width:       1360,
		Height:      860,
		MinWidth:    1024,
		MinHeight:   680,
		StartHidden: false,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 11, G: 15, B: 25, A: 1},
		OnStartup:        app.Startup,
		OnDomReady:       app.DomReady,
		OnShutdown:       app.Shutdown,
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			Theme:                windows.Dark,
		},
		Bind: []any{
			app,
		},
	})
	if err != nil {
		writeDesktopLog("wails.Run failed: " + err.Error())
		os.Exit(1)
	}
	writeDesktopLog("orbix-desktop exited cleanly")
}
