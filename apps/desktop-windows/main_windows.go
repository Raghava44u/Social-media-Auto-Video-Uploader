//go:build windows

package main

import (
	"context"
	"embed"
	"log/slog"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app, err := NewApp()
	if err != nil {
		slog.Error("failed to initialize desktop app", "error", err)
		os.Exit(1)
	}

	app.pipeline.Emit = func(eventName string, data interface{}) {
		if app.ctx != nil {
			runtime.EventsEmit(app.ctx, eventName, data)
		}
	}
	app.openBrowser = func(url string) {
		if app.ctx != nil {
			runtime.BrowserOpenURL(app.ctx, url)
		}
	}

	err = wails.Run(&options.App{
		Title:  "Social Media Auto Video Uploader",
		Width:  1240,
		Height: 820,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.Startup,
		OnShutdown: func(_ context.Context) { app.Shutdown() },
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		slog.Error("wails window failed", "error", err)
		os.Exit(1)
	}
}
