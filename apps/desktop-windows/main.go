package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// main boots the Windows desktop application engine (Wails v2 runtime binds App methods in Windows builds).
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	app, err := NewApp()
	if err != nil {
		slog.Error("failed to initialize desktop app", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	app.Startup(ctx)
	slog.Info("Social Media Auto Video Uploader desktop agent running")
	<-ctx.Done()
	app.Shutdown()
}
