package api

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/compliance"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/config"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/models"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/ratelimit"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/realtime"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/security"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/store"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/instagram"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/openai"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/razorpay"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/youtube"
)

// Server wires together all backend dependencies and HTTP routes.
type Server struct {
	Cfg       *config.Config
	Store     store.Store
	Hub       *realtime.Hub
	Limiter   *ratelimit.Limiter
	OpenAI    *openai.Client
	YouTube   *youtube.Client
	Instagram *instagram.Client
	Razorpay  *razorpay.Client
}

// NewRouter builds the Gin engine with all middleware and v1 routes.
func NewRouter(s *Server) *gin.Engine {
	if s.Cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(SecurityHeadersMiddleware())
	r.Use(CORSMiddleware(s.Cfg.CORSAllowedOrigins))
	r.Use(RequestSizeLimitMiddleware(10 << 20)) // 10 MiB max JSON/frame payload
	r.Use(RateLimitMiddleware(s.Limiter, 180, time.Minute))

	v1 := r.Group("/api/v1")

	// Public routes
	v1.GET("/health", s.handleHealth)
	v1.GET("/public/config", s.handlePublicConfig)
	v1.GET("/public/plans", s.handleListPlans)
	v1.GET("/public/releases/latest", s.handleLatestRelease)
	v1.GET("/oauth/youtube/callback", s.handleYouTubeOAuthCallback)
	v1.GET("/oauth/instagram/callback", s.handleInstagramOAuthCallback)

	// Auth routes
	auth := v1.Group("/auth")
	auth.POST("/register", s.handleRegister)
	auth.POST("/login", s.handleLogin)
	auth.POST("/admin/bootstrap", s.handleAdminBootstrap)

	// Razorpay webhook (signature-verified, idempotent)
	v1.POST("/webhooks/razorpay", s.handleRazorpayWebhook)

	// Authenticated routes
	authed := v1.Group("")
	authed.Use(AuthMiddleware(s.Cfg))
	{
		authed.POST("/auth/mfa/setup", s.handleMFASetup)
		authed.POST("/auth/mfa/verify", s.handleMFAVerify)

		// Customer / Tenant-scoped routes
		tenant := authed.Group("")
		tenant.Use(RequireTenant())
		{
			tenant.GET("/tenant/overview", s.handleTenantOverview)
			tenant.GET("/tenant/preferences", s.handleGetPreferences)
			tenant.PUT("/tenant/preferences", s.handleUpdatePreferences)
			tenant.GET("/tenant/notifications", s.handleListNotifications)

			tenant.POST("/devices/register", s.handleRegisterDevice)
			tenant.GET("/devices", s.handleListDevices)

			tenant.POST("/videos/sync", s.handleSyncVideo)
			tenant.GET("/videos", s.handleListVideos)
			tenant.GET("/videos/:jobId", s.handleGetVideo)
			tenant.PATCH("/videos/:jobId/metadata", s.handleUpdateVideoMetadata)
			tenant.POST("/videos/:jobId/reschedule", s.handleRescheduleVideo)
			tenant.POST("/videos/:jobId/approve", s.handleApproveVideo)
			tenant.POST("/videos/:jobId/cancel", s.handleCancelVideo)
			tenant.POST("/videos/:jobId/retry", s.handleRetryVideo)

			tenant.POST("/duplicate/check", s.handleDuplicateCheck)
			tenant.POST("/ai/analyze", s.handleAIAnalyze)

			tenant.GET("/oauth/youtube/start", s.handleYouTubeOAuthStart)
			tenant.GET("/oauth/instagram/start", s.handleInstagramOAuthStart)
			tenant.GET("/accounts", s.handleListAccounts)
			tenant.POST("/accounts/connect-demo", s.handleConnectDemoAccount)
			tenant.DELETE("/accounts/:accountId", s.handleDisconnectAccount)

			tenant.GET("/billing/subscription", s.handleGetSubscription)
			tenant.GET("/billing/payments", s.handleListPayments)
			tenant.POST("/billing/checkout", s.handleBillingCheckout)
			tenant.POST("/billing/verify", s.handleBillingVerify)

			tenant.GET("/events/stream", s.handleEventsStream)
		}

		// Super Admin routes (MFA required when MFA is enabled on admin account, or strictly enforced in production)
		admin := authed.Group("/admin")
		admin.Use(RequireSuperAdmin(s.Cfg.AppEnv == "production"))
		{
			admin.GET("/overview", s.handleAdminOverview)
			admin.GET("/tenants", s.handleAdminListTenants)
			admin.POST("/tenants/:tenantId/suspend", s.handleAdminSuspendTenant)
			admin.POST("/tenants/:tenantId/reactivate", s.handleAdminReactivateTenant)
			admin.POST("/tenants/:tenantId/credits", s.handleAdminAdjustCredits)
			admin.GET("/expenses", s.handleAdminListExpenses)
			admin.POST("/expenses", s.handleAdminAddExpense)
			admin.GET("/reports/pnl.csv", s.handleAdminExportPnLCSV)
			admin.GET("/kill-switches", s.handleAdminGetKillSwitches)
			admin.PUT("/kill-switches", s.handleAdminSetKillSwitch)
		}
	}

	return r
}

func (s *Server) handleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok", "timestamp": time.Now().UTC()})
}

func (s *Server) handlePublicConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"payments_enabled":    s.Cfg.PaymentsEnabled,
		"github_releases_url": "https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest",
	})
}

func (s *Server) handleListPlans(c *gin.Context) {
	plans, err := s.Store.ListPlans(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"plans": plans})
}

func (s *Server) handleLatestRelease(c *gin.Context) {
	rel, err := s.Store.GetLatestRelease(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rel)
}

func (s *Server) handleRegister(c *gin.Context) {
	var req struct {
		Email      string `json:"email" binding:"required,email"`
		FullName   string `json:"full_name" binding:"required,min=2"`
		Password   string `json:"password" binding:"required,min=8"`
		TenantName string `json:"tenant_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, tenant, err := s.Store.CreateCustomerAndTenant(c.Request.Context(), req.Email, req.FullName, hash, req.TenantName)
	if err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			c.JSON(http.StatusConflict, gin.H{"error": "email already registered"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	tok, err := security.GenerateAccessToken(user.ID, tenant.ID, "customer", false, s.Cfg.SessionSecret, s.Cfg.JWTIssuer, 24*time.Hour)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.AddAuditLog(c.Request.Context(), tenant.ID, user.ID, "user.registered", "user", user.ID, c.ClientIP())
	c.JSON(http.StatusCreated, gin.H{
		"access_token": tok,
		"user":         user,
		"tenant":       tenant,
	})
}

func (s *Server) handleLogin(c *gin.Context) {
	var req struct {
		Email    string `json:"email" binding:"required,email"`
		Password string `json:"password" binding:"required"`
		TOTPCode string `json:"totp_code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, tid, role, err := s.Store.GetUserByEmail(c.Request.Context(), req.Email)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	ok, err := security.VerifyPassword(req.Password, user.PasswordHash)
	if err != nil || !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	mfaVerified := false
	if user.MFAEnabled {
		if req.TOTPCode == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "mfa_required", "mfa_required": true})
			return
		}
		sec, err := security.DecryptSecret(user.MFASecretEncrypted, s.Cfg.TokenEncryptionKey)
		if err != nil || !security.VerifyTOTPCode(req.TOTPCode, sec) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid MFA code"})
			return
		}
		mfaVerified = true
	}
	tok, err := security.GenerateAccessToken(user.ID, tid, role, mfaVerified, s.Cfg.SessionSecret, s.Cfg.JWTIssuer, 24*time.Hour)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.AddAuditLog(c.Request.Context(), tid, user.ID, "user.login", "user", user.ID, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{
		"access_token": tok,
		"user":         user,
		"tenant_id":    tid,
		"role":         role,
		"mfa_verified": mfaVerified,
	})
}

func (s *Server) handleAdminBootstrap(c *gin.Context) {
	var req struct {
		BootstrapToken string `json:"bootstrap_token" binding:"required"`
		Email          string `json:"email" binding:"required,email"`
		FullName       string `json:"full_name" binding:"required"`
		Password       string `json:"password" binding:"required,min=12"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	expected := s.Cfg.SuperAdminBootstrapToken
	if expected == "" || strings.HasPrefix(expected, "replace_") || req.BootstrapToken != expected {
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid bootstrap token"})
		return
	}
	hash, err := security.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	u, err := s.Store.CreateSuperAdmin(c.Request.Context(), req.Email, req.FullName, hash)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	tok, _ := security.GenerateAccessToken(u.ID, "", "super_admin", false, s.Cfg.SessionSecret, s.Cfg.JWTIssuer, 12*time.Hour)
	c.JSON(http.StatusCreated, gin.H{"user": u, "access_token": tok})
}

func (s *Server) handleMFASetup(c *gin.Context) {
	uid := c.GetString(ctxUserID)
	u, err := s.Store.GetUserByID(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	sec, uri, err := security.GenerateTOTPSecret(u.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	enc, err := security.EncryptSecret(sec, s.Cfg.TokenEncryptionKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := s.Store.UpdateUserMFA(c.Request.Context(), uid, enc, false); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"secret": sec, "otpauth_url": uri})
}

func (s *Server) handleMFAVerify(c *gin.Context) {
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	uid := c.GetString(ctxUserID)
	u, err := s.Store.GetUserByID(c.Request.Context(), uid)
	if err != nil || u.MFASecretEncrypted == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "MFA not initialized"})
		return
	}
	sec, err := security.DecryptSecret(u.MFASecretEncrypted, s.Cfg.TokenEncryptionKey)
	if err != nil || !security.VerifyTOTPCode(req.Code, sec) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid TOTP code"})
		return
	}
	_ = s.Store.UpdateUserMFA(c.Request.Context(), uid, u.MFASecretEncrypted, true)
	tok, _ := security.GenerateAccessToken(uid, c.GetString(ctxTenantID), c.GetString(ctxRole), true, s.Cfg.SessionSecret, s.Cfg.JWTIssuer, 12*time.Hour)
	c.JSON(http.StatusOK, gin.H{"mfa_verified": true, "access_token": tok})
}

func (s *Server) handleTenantOverview(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	stats, err := s.Store.GetDashboardStats(c.Request.Context(), tid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	sub, _ := s.Store.GetSubscription(c.Request.Context(), tid)
	prefs, _ := s.Store.GetPreferences(c.Request.Context(), tid)
	devices, _ := s.Store.ListDevices(c.Request.Context(), tid)
	c.JSON(http.StatusOK, gin.H{
		"stats":        stats,
		"subscription": sub,
		"preferences":  prefs,
		"devices":      devices,
	})
}

func (s *Server) handleGetPreferences(c *gin.Context) {
	prefs, err := s.Store.GetPreferences(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, prefs)
}

func (s *Server) handleUpdatePreferences(c *gin.Context) {
	var prefs models.PublishingPreferences
	if err := c.ShouldBindJSON(&prefs); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated, err := s.Store.UpdatePreferences(c.Request.Context(), c.GetString(ctxTenantID), prefs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(c.GetString(ctxTenantID), "preferences.updated", updated)
	c.JSON(http.StatusOK, updated)
}

func (s *Server) handleListNotifications(c *gin.Context) {
	items, err := s.Store.ListNotifications(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"notifications": items})
}

func (s *Server) handleRegisterDevice(c *gin.Context) {
	var d models.Device
	if err := c.ShouldBindJSON(&d); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	d.TenantID = c.GetString(ctxTenantID)
	d.UserID = c.GetString(ctxUserID)
	saved, err := s.Store.UpsertDevice(c.Request.Context(), d)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(d.TenantID, "device.heartbeat", saved)
	c.JSON(http.StatusOK, saved)
}

func (s *Server) handleListDevices(c *gin.Context) {
	items, err := s.Store.ListDevices(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"devices": items})
}

func (s *Server) handleSyncVideo(c *gin.Context) {
	var job models.VideoJobView
	if err := c.ShouldBindJSON(&job); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tid := c.GetString(ctxTenantID)
	saved, err := s.Store.SyncVideoJob(c.Request.Context(), tid, job)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", saved)
	c.JSON(http.StatusOK, saved)
}

func (s *Server) handleListVideos(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, total, err := s.Store.ListVideoJobs(c.Request.Context(), c.GetString(ctxTenantID), store.VideoFilter{
		Search: c.Query("search"),
		State:  c.Query("state"),
		SortBy: c.Query("sort"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func (s *Server) handleGetVideo(c *gin.Context) {
	job, err := s.Store.GetVideoJob(c.Request.Context(), c.GetString(ctxTenantID), c.Param("jobId"))
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, store.ErrForbidden) {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleUpdateVideoMetadata(c *gin.Context) {
	var meta models.GeneratedMetadata
	if err := c.ShouldBindJSON(&meta); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tid := c.GetString(ctxTenantID)
	job, err := s.Store.UpdateVideoMetadata(c.Request.Context(), tid, c.Param("jobId"), meta)
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, store.ErrForbidden) {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", job)
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleRescheduleVideo(c *gin.Context) {
	var req struct {
		ScheduledPublishAt time.Time `json:"scheduled_publish_at" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tid := c.GetString(ctxTenantID)
	job, err := s.Store.RescheduleVideoJob(c.Request.Context(), tid, c.Param("jobId"), req.ScheduledPublishAt)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", job)
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleApproveVideo(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	job, err := s.Store.UpdateVideoJobState(c.Request.Context(), tid, c.Param("jobId"), models.StateQueued, "")
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", job)
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleCancelVideo(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	job, err := s.Store.UpdateVideoJobState(c.Request.Context(), tid, c.Param("jobId"), models.StateCancelled, "cancelled by customer")
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", job)
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleRetryVideo(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	existing, err := s.Store.GetVideoJob(c.Request.Context(), tid, c.Param("jobId"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	if existing.ComplianceDecision == models.ComplianceRed {
		c.JSON(http.StatusConflict, gin.H{"error": "cannot retry a policy-rejected (RED) job"})
		return
	}
	job, err := s.Store.UpdateVideoJobState(c.Request.Context(), tid, c.Param("jobId"), models.StateRetryPending, "")
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "video.updated", job)
	c.JSON(http.StatusOK, job)
}

func (s *Server) handleDuplicateCheck(c *gin.Context) {
	var req struct {
		Platform             string `json:"platform" binding:"required"`
		DestinationAccountID string `json:"destination_account_id" binding:"required"`
		SHA256Hash           string `json:"sha256_hash" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	isDup, err := s.Store.CheckDuplicate(c.Request.Context(), c.GetString(ctxTenantID), req.Platform, req.DestinationAccountID, req.SHA256Hash)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"is_duplicate": isDup})
}

func (s *Server) handleAIAnalyze(c *gin.Context) {
	switches, _ := s.Store.GetKillSwitches(c.Request.Context())
	if switches["ai_processing"] {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AI processing is temporarily paused by administrator"})
		return
	}

	var req struct {
		JobID            string   `json:"job_id"`
		Transcript       string   `json:"transcript"`
		Language         string   `json:"language"`
		DurationSeconds  float64  `json:"duration_seconds"`
		AspectRatio      string   `json:"aspect_ratio"`
		SampledFramesB64 []string `json:"sampled_frames_b64"`
		PreferredTone    string   `json:"preferred_tone"`
		OwnershipOK      bool     `json:"ownership_confirmed"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	tid := c.GetString(ctxTenantID)
	if err := s.Store.ReserveCredit(c.Request.Context(), tid, req.JobID); err != nil {
		c.JSON(http.StatusPaymentRequired, gin.H{"error": err.Error()})
		return
	}

	cleanedTranscript, _ := compliance.SanitizeUntrustedText(req.Transcript)

	meta, usage, err := s.OpenAI.GenerateMetadata(c.Request.Context(), openai.AnalyzeRequest{
		Transcript:       cleanedTranscript,
		Language:         req.Language,
		DurationSeconds:  req.DurationSeconds,
		AspectRatio:      req.AspectRatio,
		SampledFramesB64: req.SampledFramesB64,
		PreferredTone:    req.PreferredTone,
	})
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	mod, _ := s.OpenAI.ModerateText(c.Request.Context(), meta.YouTube.Title+"\n"+meta.YouTube.Description+"\n"+meta.Instagram.Caption)

	_ = s.Store.RecordAIUsage(c.Request.Context(), tid, req.JobID, usage.ModelName, usage.RequestID,
		usage.InputTokens, usage.CachedInputTokens, usage.OutputTokens, usage.ImageUnits, usage.EstimatedCostPaise)

	converted := models.GeneratedMetadata{
		ContentSummary: meta.ContentSummary,
		Language:       meta.Language,
		YouTube: models.YouTubeMetadata{
			Title:              meta.YouTube.Title,
			Description:        meta.YouTube.Description,
			Hashtags:           meta.YouTube.Hashtags,
			Tags:               meta.YouTube.Tags,
			CategorySuggestion: meta.YouTube.CategorySuggestion,
			ThumbnailTimestamp: meta.YouTube.ThumbnailTimestamp,
		},
		Instagram: models.InstagramMetadata{
			Caption:        meta.Instagram.Caption,
			Hashtags:       meta.Instagram.Hashtags,
			CoverTimestamp: meta.Instagram.CoverTimestamp,
		},
		Compliance: models.ComplianceMeta{
			RiskLevel:      meta.Compliance.RiskLevel,
			Flags:          meta.Compliance.Flags,
			RequiresReview: meta.Compliance.RequiresReview,
		},
	}

	ownershipOK := req.OwnershipOK
	if !ownershipOK {
		if prefs, err := s.Store.GetPreferences(c.Request.Context(), tid); err == nil && prefs.ContentOwnershipConfirmed {
			ownershipOK = true
		}
	}

	compResult := compliance.Evaluate(compliance.CheckInput{
		FormatValid:        true,
		ModerationFlagged:  mod != nil && mod.Flagged,
		OwnershipConfirmed: ownershipOK,
		AccountAuthorized:  true,
		RateLimitOK:        true,
		QuotaOK:            true,
		Metadata:           converted,
		Transcript:         req.Transcript,
	})

	_ = s.Store.ConsumeCredit(c.Request.Context(), tid, req.JobID)
	c.JSON(http.StatusOK, gin.H{
		"metadata":   converted,
		"usage":      usage,
		"compliance": compResult,
	})
}

func (s *Server) handleYouTubeOAuthStart(c *gin.Context) {
	state, _ := security.RandomTokenHex(16)
	verifier, _ := security.RandomTokenHex(32)
	c.JSON(http.StatusOK, gin.H{
		"platform":              "youtube",
		"configured":            s.YouTube.IsConfigured(),
		"confirmation_required": true,
		"requested_permissions": []string{
			"https://www.googleapis.com/auth/youtube.upload (Upload and schedule videos on your channel)",
			"https://www.googleapis.com/auth/youtube.readonly (Verify your channel ID and title)",
		},
		"auth_url": s.YouTube.BuildAuthURL(state, verifier),
		"state":    state,
	})
}

func (s *Server) handleYouTubeOAuthCallback(c *gin.Context) {
	code := c.Query("code")
	state := c.Query("state")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing authorization code"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"platform": "youtube",
		"status":   "authorization_code_received",
		"state":    state,
	})
}

func (s *Server) handleInstagramOAuthStart(c *gin.Context) {
	state, _ := security.RandomTokenHex(16)
	c.JSON(http.StatusOK, gin.H{
		"platform":              "instagram",
		"configured":            s.Instagram.IsConfigured(),
		"confirmation_required": true,
		"account_requirement":   "Instagram Business or Creator account required",
		"requested_permissions": []string{
			"instagram_business_basic (Verify your Business/Creator profile)",
			"instagram_business_content_publish (Publish Reels to your account)",
		},
		"auth_url": s.Instagram.BuildAuthURL(state),
		"state":    state,
	})
}

func (s *Server) handleInstagramOAuthCallback(c *gin.Context) {
	code := c.Query("code")
	state := c.Query("state")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing authorization code"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"platform": "instagram",
		"status":   "authorization_code_received",
		"state":    state,
	})
}

func (s *Server) handleListAccounts(c *gin.Context) {
	accs, err := s.Store.ListConnectedAccounts(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"accounts": accs})
}

func (s *Server) handleConnectDemoAccount(c *gin.Context) {
	var req struct {
		Platform    string `json:"platform" binding:"required"`
		DisplayName string `json:"display_name" binding:"required"`
		AccountType string `json:"account_type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Platform == "instagram" {
		if req.AccountType == "" {
			req.AccountType = "BUSINESS"
		}
		if err := instagram.ValidateProfessionalAccount(req.AccountType); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	acc, err := s.Store.UpsertConnectedAccount(c.Request.Context(), models.ConnectedAccount{
		TenantID:    c.GetString(ctxTenantID),
		Platform:    req.Platform,
		ExternalID:  "demo-" + req.Platform,
		DisplayName: req.DisplayName,
		AccountType: req.AccountType,
		Status:      "connected",
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, acc)
}

func (s *Server) handleDisconnectAccount(c *gin.Context) {
	err := s.Store.DisconnectAccount(c.Request.Context(), c.GetString(ctxTenantID), c.Param("accountId"))
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, store.ErrForbidden) {
			status = http.StatusForbidden
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"disconnected": true})
}

func (s *Server) handleGetSubscription(c *gin.Context) {
	sub, err := s.Store.GetSubscription(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, sub)
}

func (s *Server) handleListPayments(c *gin.Context) {
	items, err := s.Store.ListPayments(c.Request.Context(), c.GetString(ctxTenantID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"payments": items})
}

func (s *Server) handleBillingCheckout(c *gin.Context) {
	if !s.Cfg.PaymentsEnabled {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "payment methods are currently disabled"})
		return
	}
	var req struct {
		PlanCode string `json:"plan_code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	plans, _ := s.Store.ListPlans(c.Request.Context())
	var selected *models.Plan
	for i := range plans {
		if plans[i].Code == req.PlanCode {
			selected = &plans[i]
			break
		}
	}
	if selected == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "plan not found"})
		return
	}
	order, err := s.Razorpay.CreateOrder(c.Request.Context(), selected.PricePaise, fmt.Sprintf("rcpt_%s_%d", selected.Code, time.Now().Unix()))
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"order":       order,
		"plan":        selected,
		"razorpay_key": s.Cfg.RazorpayKeyID,
		"mode":        s.Cfg.RazorpayMode,
	})
}

func (s *Server) handleBillingVerify(c *gin.Context) {
	if !s.Cfg.PaymentsEnabled {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "payment methods are currently disabled"})
		return
	}
	var req struct {
		PlanCode          string `json:"plan_code" binding:"required"`
		RazorpayOrderID   string `json:"razorpay_order_id" binding:"required"`
		RazorpayPaymentID string `json:"razorpay_payment_id" binding:"required"`
		RazorpaySignature string `json:"razorpay_signature" binding:"required"`
		AmountPaise       int64  `json:"amount_paise" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if s.Razorpay.IsConfigured() {
		if !razorpay.VerifyPaymentSignature(req.RazorpayOrderID, req.RazorpayPaymentID, req.RazorpaySignature, s.Cfg.RazorpayKeySecret) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payment signature"})
			return
		}
	} else if s.Cfg.RazorpayMode != "test" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "razorpay credentials missing in non-test mode"})
		return
	}

	tid := c.GetString(ctxTenantID)
	now := time.Now().UTC()
	fee := (req.AmountPaise * 236) / 10000 // ~2.36% illustrative Razorpay fee
	_, _ = s.Store.RecordPayment(c.Request.Context(), models.PaymentRecord{
		TenantID:          tid,
		RazorpayOrderID:   req.RazorpayOrderID,
		RazorpayPaymentID: req.RazorpayPaymentID,
		AmountPaise:       req.AmountPaise,
		FeePaise:          fee,
		Status:            "captured",
		Method:            "upi",
		ReceiptNumber:     "RCPT-" + req.RazorpayOrderID,
		PaidAt:            &now,
	})
	sub, err := s.Store.ActivateSubscription(c.Request.Context(), tid, req.PlanCode, req.RazorpayOrderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	s.Hub.Publish(tid, "subscription.activated", sub)
	c.JSON(http.StatusOK, gin.H{"verified": true, "subscription": sub})
}

func (s *Server) handleRazorpayWebhook(c *gin.Context) {
	rawBody, err := io.ReadAll(io.LimitReader(c.Request.Body, 2<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unable to read body"})
		return
	}
	sig := c.GetHeader("X-Razorpay-Signature")
	if s.Cfg.RazorpayWebhookSecret != "" && !strings.HasPrefix(s.Cfg.RazorpayWebhookSecret, "replace_") {
		if !razorpay.VerifyWebhookSignature(rawBody, sig, s.Cfg.RazorpayWebhookSecret) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid webhook signature"})
			return
		}
	}
	var evt struct {
		Event   string `json:"event"`
		Account string `json:"account_id"`
		Payload struct {
			Payment struct {
				Entity struct {
					ID string `json:"id"`
				} `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(rawBody, &evt); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON"})
		return
	}
	eventKey := evt.Event + ":" + evt.Payload.Payment.Entity.ID
	isNew, err := s.Store.RecordWebhookEventIdempotent(c.Request.Context(), eventKey, evt.Event)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !isNew {
		c.JSON(http.StatusOK, gin.H{"status": "duplicate_ignored"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "processed"})
}

func (s *Server) handleEventsStream(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	ch := s.Hub.Subscribe(tid)
	defer s.Hub.Unsubscribe(tid, ch)

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")

	c.SSEvent("connected", gin.H{"tenant_id": tid, "timestamp": time.Now().UTC()})
	c.Writer.Flush()

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			c.SSEvent("update", string(msg))
			c.Writer.Flush()
		case <-keepAlive.C:
			c.SSEvent("ping", time.Now().UTC().Unix())
			c.Writer.Flush()
		}
	}
}

func (s *Server) handleAdminOverview(c *gin.Context) {
	overview, err := s.Store.GetAdminOverview(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, overview)
}

func (s *Server) handleAdminListTenants(c *gin.Context) {
	tenants, err := s.Store.ListAllTenants(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"tenants": tenants})
}

func (s *Server) handleAdminSuspendTenant(c *gin.Context) {
	var req struct {
		Reason string `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := s.Store.SuspendTenant(c.Request.Context(), c.Param("tenantId"), req.Reason, c.GetString(ctxUserID)); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"suspended": true})
}

func (s *Server) handleAdminReactivateTenant(c *gin.Context) {
	if err := s.Store.ReactivateTenant(c.Request.Context(), c.Param("tenantId"), c.GetString(ctxUserID)); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"reactivated": true})
}

func (s *Server) handleAdminAdjustCredits(c *gin.Context) {
	var req struct {
		Delta  int    `json:"delta" binding:"required"`
		Reason string `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := s.Store.AdjustTenantCredits(c.Request.Context(), c.Param("tenantId"), req.Delta, req.Reason, c.GetString(ctxUserID)); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.AddAuditLog(c.Request.Context(), c.Param("tenantId"), c.GetString(ctxUserID), "admin.adjust_credits", "tenant", c.Param("tenantId"), c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"adjusted": true})
}

func (s *Server) handleAdminListExpenses(c *gin.Context) {
	items, err := s.Store.ListOperatingExpenses(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"expenses": items})
}

func (s *Server) handleAdminAddExpense(c *gin.Context) {
	var exp models.OperatingExpense
	if err := c.ShouldBindJSON(&exp); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	saved, err := s.Store.AddOperatingExpense(c.Request.Context(), exp)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, saved)
}

func (s *Server) handleAdminExportPnLCSV(c *gin.Context) {
	p := s.Store.GetProfitSummary(c.Request.Context())
	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=pnl-report.csv")
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"Metric", "Amount_Paise", "Amount_INR"})
	rows := [][]string{
		{"Gross Revenue", fmt.Sprintf("%d", p.GrossRevenuePaise), fmt.Sprintf("%.2f", float64(p.GrossRevenuePaise)/100)},
		{"Refunds", fmt.Sprintf("%d", p.RefundsPaise), fmt.Sprintf("%.2f", float64(p.RefundsPaise)/100)},
		{"Payment Processing Fees", fmt.Sprintf("%d", p.PaymentFeesPaise), fmt.Sprintf("%.2f", float64(p.PaymentFeesPaise)/100)},
		{"AI Expenses", fmt.Sprintf("%d", p.AIExpensesPaise), fmt.Sprintf("%.2f", float64(p.AIExpensesPaise)/100)},
		{"Hosting Expenses", fmt.Sprintf("%d", p.HostingExpensesPaise), fmt.Sprintf("%.2f", float64(p.HostingExpensesPaise)/100)},
		{"Storage Expenses", fmt.Sprintf("%d", p.StorageExpensesPaise), fmt.Sprintf("%.2f", float64(p.StorageExpensesPaise)/100)},
		{"Notification Expenses", fmt.Sprintf("%d", p.NotificationExpensePaise), fmt.Sprintf("%.2f", float64(p.NotificationExpensePaise)/100)},
		{"Other Expenses", fmt.Sprintf("%d", p.OtherExpensesPaise), fmt.Sprintf("%.2f", float64(p.OtherExpensesPaise)/100)},
		{"Operating Profit Before Tax", fmt.Sprintf("%d", p.OperatingProfitPaise), fmt.Sprintf("%.2f", float64(p.OperatingProfitPaise)/100)},
		{"Monthly Target", fmt.Sprintf("%d", p.MonthlyTargetPaise), fmt.Sprintf("%.2f", float64(p.MonthlyTargetPaise)/100)},
	}
	_ = w.WriteAll(rows)
	w.Flush()
}

func (s *Server) handleAdminGetKillSwitches(c *gin.Context) {
	ks, err := s.Store.GetKillSwitches(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"kill_switches": ks})
}

func (s *Server) handleAdminSetKillSwitch(c *gin.Context) {
	var req struct {
		Key     string `json:"key" binding:"required"`
		Enabled bool   `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := s.Store.SetKillSwitch(c.Request.Context(), req.Key, req.Enabled, c.GetString(ctxUserID)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.AddAuditLog(c.Request.Context(), "", c.GetString(ctxUserID), "admin.kill_switch", "system_setting", req.Key, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{"key": req.Key, "enabled": req.Enabled})
}
