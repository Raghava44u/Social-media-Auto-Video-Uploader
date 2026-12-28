package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/api"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/config"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/ratelimit"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/realtime"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/store"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/instagram"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/openai"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/razorpay"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/youtube"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	st := store.NewMemoryStore()

	srv := &api.Server{
		Cfg:       cfg,
		Store:     st,
		Hub:       realtime.NewHub(),
		Limiter:   ratelimit.NewLimiter(),
		OpenAI:    openai.NewClient(cfg.OpenAIAPIKey, cfg.OpenAIModel, cfg.OpenAIModerationModel),
		YouTube:   youtube.NewClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleRedirectURI),
		Instagram: instagram.NewClient(cfg.MetaAppID, cfg.MetaAppSecret, cfg.MetaRedirectURI),
		Razorpay:  razorpay.NewClient(cfg.RazorpayMode, cfg.RazorpayKeyID, cfg.RazorpayKeySecret, cfg.RazorpayWebhookSecret),
	}

	router := api.NewRouter(srv)
	go srv.StartAutoWatcher(context.Background())
	addr := ":" + cfg.APIPort
	slog.Info("starting centralized backend API", "addr", addr, "env", cfg.AppEnv)

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}
