package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/compliance"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/config"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/models"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/ratelimit"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/realtime"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/scheduling"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/security"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/store"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/instagram"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/openai"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/razorpay"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/youtube"
)

type pendingOAuthState struct {
	tenantID     string
	codeVerifier string
	expiresAt    time.Time
}

type storedYouTubeToken struct {
	accessTokenEnc  string
	refreshTokenEnc string
	expiresAt       time.Time
}

type watchedFolderConfig struct {
	FolderPath    string `json:"folder_path"`
	PrivacyStatus string `json:"privacy_status"`
	Timezone      string `json:"timezone"`
	AutoEnabled   bool   `json:"auto_enabled"`
}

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

	oauthMu        sync.Mutex
	oauthStates    map[string]pendingOAuthState
	ytTokens       map[string]storedYouTubeToken
	watchedFolders map[string]watchedFolderConfig
	inFlightFiles  map[string]bool
	lastUploadAt   map[string]time.Time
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
	auth.POST("/local-session", s.handleLocalSession)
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

			tenant.POST("/local-folder/scan", s.handleScanLocalFolder)
			tenant.POST("/local-folder/upload", s.handleUploadLocalFolderVideo)
			tenant.GET("/local-folder/watch", s.handleGetWatchedFolder)
			tenant.POST("/local-folder/watch", s.handleSetWatchedFolder)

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
		"payments_enabled":         s.Cfg.PaymentsEnabled,
		"allow_guest_mode":         s.Cfg.AllowGuestMode,
		"youtube_oauth_configured": s.YouTube.IsConfigured(),
		"github_releases_url":      "https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest",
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

func (s *Server) handleLocalSession(c *gin.Context) {
	if !s.Cfg.AllowGuestMode {
		c.JSON(http.StatusForbidden, gin.H{"error": "guest/local mode is disabled; please sign in"})
		return
	}
	const localEmail = "local@autouploader.local"
	user, tid, role, err := s.Store.GetUserByEmail(c.Request.Context(), localEmail)
	if err != nil {
		randPass, _ := security.RandomTokenHex(24)
		hash, hashErr := security.HashPassword(randPass)
		if hashErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": hashErr.Error()})
			return
		}
		var tenant *models.Tenant
		user, tenant, err = s.Store.CreateCustomerAndTenant(c.Request.Context(), localEmail, "Local Workspace", hash, "Local YouTube Workspace")
		if err != nil && !errors.Is(err, store.ErrDuplicate) {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, store.ErrDuplicate) {
			user, tid, role, err = s.Store.GetUserByEmail(c.Request.Context(), localEmail)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		} else {
			tid = tenant.ID
			role = "customer"
		}
	}
	tok, err := security.GenerateAccessToken(user.ID, tid, role, false, s.Cfg.SessionSecret, s.Cfg.JWTIssuer, 24*time.Hour)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.Store.AddAuditLog(c.Request.Context(), tid, user.ID, "user.local_session", "user", user.ID, c.ClientIP())
	c.JSON(http.StatusOK, gin.H{
		"access_token": tok,
		"user":         user,
		"tenant_id":    tid,
		"role":         role,
		"guest_mode":   true,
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

func (s *Server) portalBaseURL() string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("CUSTOMER_PORTAL_URL")), "/"); v != "" {
		return v
	}
	return "http://localhost:5174"
}

func (s *Server) handleYouTubeOAuthStart(c *gin.Context) {
	state, _ := security.RandomTokenHex(16)
	verifier, _ := security.RandomTokenHex(32)
	s.oauthMu.Lock()
	if s.oauthStates == nil {
		s.oauthStates = make(map[string]pendingOAuthState)
	}
	now := time.Now().UTC()
	for k, v := range s.oauthStates {
		if now.After(v.expiresAt) {
			delete(s.oauthStates, k)
		}
	}
	s.oauthStates[state] = pendingOAuthState{
		tenantID:     c.GetString(ctxTenantID),
		codeVerifier: verifier,
		expiresAt:    now.Add(15 * time.Minute),
	}
	s.oauthMu.Unlock()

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
	portalURL := s.portalBaseURL()
	if oauthErr := c.Query("error"); oauthErr != "" {
		c.Redirect(http.StatusFound, portalURL+"/?youtube_error="+url.QueryEscape("Google Sign-In was cancelled or denied: "+oauthErr))
		return
	}
	code := c.Query("code")
	state := c.Query("state")
	if code == "" || state == "" {
		c.Redirect(http.StatusFound, portalURL+"/?youtube_error="+url.QueryEscape("Missing authorization code or state from Google."))
		return
	}

	s.oauthMu.Lock()
	ps, ok := s.oauthStates[state]
	if ok {
		delete(s.oauthStates, state)
	}
	s.oauthMu.Unlock()

	if !ok || time.Now().UTC().After(ps.expiresAt) {
		c.Redirect(http.StatusFound, portalURL+"/?youtube_error="+url.QueryEscape("Your Google Sign-In session expired. Please click Sign in with Google again."))
		return
	}

	tok, err := s.YouTube.ExchangeCode(c.Request.Context(), code, ps.codeVerifier)
	if err != nil {
		c.Redirect(http.StatusFound, portalURL+"/?youtube_error="+url.QueryEscape("Failed to complete Google token exchange: "+err.Error()))
		return
	}

	externalID := "yt-" + ps.tenantID
	displayName := "Connected YouTube Channel"
	if ch, chErr := s.YouTube.GetMyChannel(c.Request.Context(), tok.AccessToken); chErr == nil && ch != nil {
		externalID = ch.ID
		if ch.Title != "" {
			displayName = ch.Title
		}
	}

	acc, err := s.Store.UpsertConnectedAccount(c.Request.Context(), models.ConnectedAccount{
		TenantID:    ps.tenantID,
		Platform:    "youtube",
		ExternalID:  externalID,
		DisplayName: displayName,
		AccountType: "CHANNEL",
		Status:      "connected",
	})
	if err != nil {
		c.Redirect(http.StatusFound, portalURL+"/?youtube_error="+url.QueryEscape("Failed to save connected YouTube channel: "+err.Error()))
		return
	}

	s.oauthMu.Lock()
	if s.ytTokens == nil {
		s.ytTokens = make(map[string]storedYouTubeToken)
	}
	accessEnc, _ := security.EncryptSecret(tok.AccessToken, s.Cfg.TokenEncryptionKey)
	refreshEnc := ""
	if tok.RefreshToken != "" {
		refreshEnc, _ = security.EncryptSecret(tok.RefreshToken, s.Cfg.TokenEncryptionKey)
	}
	expiry := time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second)
	if tok.ExpiresIn <= 0 {
		expiry = time.Now().UTC().Add(50 * time.Minute)
	}
	s.ytTokens[ps.tenantID] = storedYouTubeToken{
		accessTokenEnc:  accessEnc,
		refreshTokenEnc: refreshEnc,
		expiresAt:       expiry,
	}
	s.oauthMu.Unlock()

	s.Hub.Publish(ps.tenantID, "account.connected", acc)
	c.Redirect(http.StatusFound, portalURL+"/?youtube=connected&channel="+url.QueryEscape(displayName))
}

func (s *Server) getValidYouTubeToken(ctx context.Context, tenantID string) (string, error) {
	s.oauthMu.Lock()
	entry, ok := s.ytTokens[tenantID]
	s.oauthMu.Unlock()
	if !ok || entry.accessTokenEnc == "" {
		return "", errors.New("YouTube account is not connected yet. Click Sign in with Google to Sync YouTube first.")
	}
	accessTok, err := security.DecryptSecret(entry.accessTokenEnc, s.Cfg.TokenEncryptionKey)
	if err != nil {
		return "", err
	}
	if time.Now().UTC().Before(entry.expiresAt.Add(-2 * time.Minute)) {
		return accessTok, nil
	}
	if entry.refreshTokenEnc == "" {
		return accessTok, nil
	}
	refreshTok, err := security.DecryptSecret(entry.refreshTokenEnc, s.Cfg.TokenEncryptionKey)
	if err != nil {
		return accessTok, nil
	}
	newTok, err := s.YouTube.RefreshAccessToken(ctx, refreshTok)
	if err != nil {
		return "", fmt.Errorf("failed to refresh YouTube token (please reconnect Google): %w", err)
	}
	newEnc, _ := security.EncryptSecret(newTok.AccessToken, s.Cfg.TokenEncryptionKey)
	s.oauthMu.Lock()
	entry.accessTokenEnc = newEnc
	entry.expiresAt = time.Now().UTC().Add(time.Duration(newTok.ExpiresIn) * time.Second)
	s.ytTokens[tenantID] = entry
	s.oauthMu.Unlock()
	return newTok.AccessToken, nil
}

func isVideoFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".mov", ".mkv", ".webm", ".m4v", ".avi":
		return true
	default:
		return false
	}
}

func classifyFileDate(filename, tz string, nowUTC time.Time) (category string, normalizedDate string, scheduledUTC time.Time, err error) {
	loc, lErr := time.LoadLocation(tz)
	if lErr != nil {
		loc = time.FixedZone("IST", 5*3600+30*60)
	}
	nowLocal := nowUTC.In(loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)

	// Parse calendar date using default 09:00 local time for future scheduled dates.
	parsed, pErr := scheduling.ParseFilenameSchedule(filename, tz, "09:00", nowUTC)
	if pErr != nil {
		return "invalid_name", "", time.Time{}, pErr
	}
	fileDayStart := time.Date(parsed.Year, parsed.Month, parsed.Day, 0, 0, 0, 0, loc)

	switch {
	case fileDayStart.Before(todayStart):
		return "past_date", parsed.NormalizedDate, time.Time{}, nil
	case fileDayStart.Equal(todayStart):
		return "upload_today", parsed.NormalizedDate, nowUTC, nil
	default:
		// Future date: space multiple videos on the same date by 3 minutes
		sched := parsed.ScheduledUTC
		if parsed.SequenceIndex > 0 {
			sched = sched.Add(time.Duration(parsed.SequenceIndex*3) * time.Minute)
		}
		return "schedule_future", parsed.NormalizedDate, sched, nil
	}
}

func (s *Server) handleScanLocalFolder(c *gin.Context) {
	var req struct {
		FolderPath string `json:"folder_path" binding:"required"`
		Timezone   string `json:"timezone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	folder := strings.Trim(strings.TrimSpace(req.FolderPath), `"`)
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Folder not found: %s", folder)})
		return
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "Asia/Kolkata"
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	type scannedItem struct {
		Filename       string `json:"filename"`
		FullPath       string `json:"full_path"`
		SizeBytes      int64  `json:"size_bytes"`
		Status         string `json:"status"` // upload_today | schedule_future | past_date | already_uploaded | invalid_name
		NormalizedDate string `json:"normalized_date,omitempty"`
		ScheduledUTC   string `json:"scheduled_utc,omitempty"`
		IsPastDate     bool   `json:"is_past_date"`
		Reason         string `json:"reason,omitempty"`
	}

	nowUTC := time.Now().UTC()
	items := make([]scannedItem, 0)
	for _, ent := range entries {
		if ent.IsDir() || !isVideoFile(ent.Name()) {
			continue
		}
		fi, err := ent.Info()
		if err != nil {
			continue
		}
		item := scannedItem{
			Filename:  ent.Name(),
			FullPath:  filepath.Join(folder, ent.Name()),
			SizeBytes: fi.Size(),
		}
		if scheduling.HasTerminalStatusSuffix(ent.Name()) {
			item.Status = "already_uploaded"
			item.Reason = "Already uploaded/scheduled"
			items = append(items, item)
			continue
		}
		cat, normDate, schedUTC, cErr := classifyFileDate(ent.Name(), tz, nowUTC)
		if cErr != nil {
			item.Status = "invalid_name"
			item.Reason = cErr.Error()
			items = append(items, item)
			continue
		}
		item.Status = cat
		item.NormalizedDate = normDate
		switch cat {
		case "upload_today":
			item.Reason = "Today's video — will upload right away"
			item.ScheduledUTC = nowUTC.Format(time.RFC3339)
		case "schedule_future":
			item.Reason = "Future date — will schedule automatically on YouTube"
			item.ScheduledUTC = schedUTC.Format(time.RFC3339)
		case "past_date":
			item.IsPastDate = true
			item.Reason = "Previous date — held for review on dashboard"
		}
		items = append(items, item)
	}

	c.JSON(http.StatusOK, gin.H{
		"folder_path": folder,
		"timezone":    tz,
		"items":       items,
	})
}

func (s *Server) analyzeLocalVideo(ctx context.Context, fullPath, folder string, sizeBytes int64) (*openai.MetadataResponse, string) {
	duration := 0.0
	var framesB64 []string
	sourceNote := "filename and folder context"

	if ffprobeBin, err := exec.LookPath("ffprobe"); err == nil {
		cmd := exec.CommandContext(ctx, ffprobeBin, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", fullPath)
		if out, cErr := cmd.Output(); cErr == nil {
			if d, pErr := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); pErr == nil {
				duration = d
			}
		}
	}

	if ffmpegBin, err := exec.LookPath("ffmpeg"); err == nil && duration > 0 {
		tmpDir, tErr := os.MkdirTemp("", "yt-frames-*")
		if tErr == nil {
			defer os.RemoveAll(tmpDir)
			timestamps := []float64{duration * 0.15, duration * 0.5, duration * 0.8}
			for i, ts := range timestamps {
				outFile := filepath.Join(tmpDir, fmt.Sprintf("f_%d.jpg", i))
				cmd := exec.CommandContext(ctx, ffmpegBin, "-y", "-ss", fmt.Sprintf("%.2f", ts), "-i", fullPath, "-frames:v", "1", "-vf", "scale=480:-1", "-q:v", "5", outFile)
				if cmd.Run() == nil {
					if raw, rErr := os.ReadFile(outFile); rErr == nil && len(raw) > 0 {
						framesB64 = append(framesB64, base64.StdEncoding.EncodeToString(raw))
					}
				}
			}
			if len(framesB64) > 0 {
				sourceNote = fmt.Sprintf("%d sampled video frames", len(framesB64))
			}
		}
	}

	// Build a helpful context hint from parent folder + filename
	parentName := filepath.Base(filepath.Dir(folder))
	folderName := filepath.Base(folder)
	contextText := fmt.Sprintf("Channel/Folder context: %s / %s. Filename: %s. Size: %.1f MB. Analysis source: %s. Create an engaging, accurate YouTube title, description, 3-5 relevant hashtags, and 5-10 SEO tags matching this context.",
		parentName, folderName, filepath.Base(fullPath), float64(sizeBytes)/(1024*1024), sourceNote)

	meta, _, err := s.OpenAI.GenerateMetadata(ctx, openai.AnalyzeRequest{
		Transcript:       contextText,
		Language:         "en",
		DurationSeconds:  duration,
		AspectRatio:      "16:9",
		SampledFramesB64: framesB64,
		PreferredTone:    "engaging",
	})
	if err != nil || meta == nil {
		slog.Warn("AI metadata generation failed; using clean fallback", "error", err)
		base := strings.TrimSuffix(filepath.Base(fullPath), filepath.Ext(fullPath))
		cleanTopic := strings.ReplaceAll(strings.TrimSpace(parentName), "-", " ")
		if cleanTopic == "" || cleanTopic == "." {
			cleanTopic = "New Video"
		}
		fb := &openai.MetadataResponse{
			ContentSummary: fmt.Sprintf("%s video uploaded automatically (%s).", cleanTopic, base),
			Language:       "en",
		}
		fb.YouTube.Title = fmt.Sprintf("%s | %s", cleanTopic, base)
		fb.YouTube.Description = fmt.Sprintf("Watch our latest %s video! Subscribe for more updates.", cleanTopic)
		fb.YouTube.Hashtags = []string{"#youtube", "#video"}
		fb.YouTube.Tags = []string{strings.ToLower(cleanTopic), "youtube", "video"}
		return fb, "fallback"
	}
	return meta, sourceNote
}

func (s *Server) processLocalVideo(ctx context.Context, tid, folder, baseName, privacy, tz string, forceUpload bool) (map[string]interface{}, int, error) {
	accessTok, err := s.getValidYouTubeToken(ctx, tid)
	if err != nil {
		return nil, http.StatusUnauthorized, err
	}

	fullPath := filepath.Join(folder, baseName)
	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		return nil, http.StatusBadRequest, fmt.Errorf("Video file not found: %s", fullPath)
	}

	if tz == "" {
		tz = "Asia/Kolkata"
	}
	if privacy == "" {
		privacy = "private"
	}
	nowUTC := time.Now().UTC()
	cat, normDate, schedUTC, cErr := classifyFileDate(baseName, tz, nowUTC)
	if cErr != nil {
		return nil, http.StatusBadRequest, cErr
	}
	if cat == "past_date" && !forceUpload {
		return nil, http.StatusConflict, fmt.Errorf("Video %s has a previous date (%s). Click Upload Now Anyway to upload it manually.", baseName, normDate)
	}

	// Prevent concurrent duplicate uploads of the same file
	s.oauthMu.Lock()
	if s.inFlightFiles == nil {
		s.inFlightFiles = make(map[string]bool)
	}
	if s.inFlightFiles[fullPath] {
		s.oauthMu.Unlock()
		return nil, http.StatusConflict, fmt.Errorf("already processing %s", baseName)
	}
	s.inFlightFiles[fullPath] = true
	s.oauthMu.Unlock()
	defer func() {
		s.oauthMu.Lock()
		delete(s.inFlightFiles, fullPath)
		s.oauthMu.Unlock()
	}()

	// 1. Analyze video & generate Title, Description, Hashtags, and Tags via OpenAI
	aiMeta, analysisSource := s.analyzeLocalVideo(ctx, fullPath, folder, fi.Size())
	title := strings.TrimSpace(aiMeta.YouTube.Title)
	if title == "" {
		title = strings.TrimSuffix(baseName, filepath.Ext(baseName))
	}
	if len([]rune(title)) > 95 {
		title = string([]rune(title)[:95])
	}
	desc := strings.TrimSpace(aiMeta.YouTube.Description)
	if len(aiMeta.YouTube.Hashtags) > 0 {
		hashLine := strings.Join(aiMeta.YouTube.Hashtags, " ")
		if !strings.Contains(desc, aiMeta.YouTube.Hashtags[0]) {
			desc = strings.TrimSpace(desc + "\n\n" + hashLine)
		}
	}

	var publishAt *time.Time
	statusSuffix := "_uploaded"
	jobState := models.StateUploadAccepted
	ytStatus := "UPLOADED"
	if cat == "schedule_future" && schedUTC.After(nowUTC.Add(2*time.Minute)) {
		t := schedUTC
		publishAt = &t
		statusSuffix = "_scheduled"
		jobState = models.StateScheduled
		ytStatus = "SCHEDULED"
	}

	// Compute SHA-256
	hashBytes := sha256.Sum256([]byte(fullPath + ":" + strconv.FormatInt(fi.Size(), 10)))
	if f, oErr := os.Open(fullPath); oErr == nil {
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		copy(hashBytes[:], h.Sum(nil))
	}
	shaHex := hex.EncodeToString(hashBytes[:])

	// 2. Upload to YouTube with generated metadata
	uploaded, err := s.YouTube.UploadVideoFile(ctx, accessTok, fullPath, youtube.ResumableUploadInit{
		Title:        title,
		Description:  desc,
		Tags:         aiMeta.YouTube.Tags,
		PublishAtUTC: publishAt,
	}, privacy)
	if err != nil {
		return nil, http.StatusBadGateway, err
	}

	// 3. Rename file with _uploaded or _scheduled suffix
	renamedName := scheduling.BuildStatusFilename(baseName, statusSuffix)
	renamedPath := filepath.Join(folder, renamedName)
	if err := os.Rename(fullPath, renamedPath); err != nil {
		renamedName = baseName
	}

	job := models.VideoJobView{
		ID:                 "job-" + uploaded.VideoID,
		TenantID:           tid,
		OriginalFilename:   baseName,
		CurrentFilename:    renamedName,
		LocalFolderPath:    folder,
		FileSizeBytes:      fi.Size(),
		SHA256Hash:         shaHex,
		State:              jobState,
		DetectedAt:         time.Now().UTC(),
		ScheduledPublishAt: publishAt,
		UploadProgressPct:  100,
		YouTubeStatus:      ytStatus,
		YouTubeURL:         uploaded.URL,
		InstagramStatus:    "SKIPPED",
		GeneratedMetadata: models.GeneratedMetadata{
			ContentSummary: aiMeta.ContentSummary,
			Language:       aiMeta.Language,
			YouTube: models.YouTubeMetadata{
				Title:       title,
				Description: desc,
				Hashtags:    aiMeta.YouTube.Hashtags,
				Tags:        aiMeta.YouTube.Tags,
			},
		},
		ComplianceDecision: models.ComplianceGreen,
		UpdatedAt:          time.Now().UTC(),
	}
	saved, _ := s.Store.SyncVideoJob(ctx, tid, job)
	s.Hub.Publish(tid, "video.updated", saved)

	return map[string]interface{}{
		"video_id":        uploaded.VideoID,
		"youtube_url":     uploaded.URL,
		"new_name":        renamedName,
		"status":          ytStatus,
		"analysis_source": analysisSource,
		"metadata":        job.GeneratedMetadata.YouTube,
		"job":             saved,
	}, http.StatusOK, nil
}

func (s *Server) handleGetWatchedFolder(c *gin.Context) {
	tid := c.GetString(ctxTenantID)
	s.oauthMu.Lock()
	cfg, ok := s.watchedFolders[tid]
	s.oauthMu.Unlock()
	if !ok {
		c.JSON(http.StatusOK, gin.H{"configured": false})
		return
	}
	c.JSON(http.StatusOK, gin.H{"configured": true, "watch": cfg})
}

func (s *Server) handleSetWatchedFolder(c *gin.Context) {
	var req watchedFolderConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.FolderPath = strings.Trim(strings.TrimSpace(req.FolderPath), `"`)
	info, err := os.Stat(req.FolderPath)
	if err != nil || !info.IsDir() {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Folder not found: %s", req.FolderPath)})
		return
	}
	if req.Timezone == "" {
		req.Timezone = "Asia/Kolkata"
	}
	if req.PrivacyStatus == "" {
		req.PrivacyStatus = "private"
	}
	// Always enable automatic background watching when a folder is saved
	req.AutoEnabled = true

	tid := c.GetString(ctxTenantID)
	s.oauthMu.Lock()
	if s.watchedFolders == nil {
		s.watchedFolders = make(map[string]watchedFolderConfig)
	}
	s.watchedFolders[tid] = req
	s.oauthMu.Unlock()

	go s.runAutoWatchPass(context.Background(), tid, req)
	c.JSON(http.StatusOK, gin.H{"saved": true, "watch": req})
}

const minGapBetweenUploads = 3 * time.Minute

// StartAutoWatcher periodically checks watched folders and automatically analyzes + uploads/schedules
// Today and Future DD_MM_YYYY videos in strict date-priority order with a time gap between uploads.
func (s *Server) StartAutoWatcher(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.oauthMu.Lock()
			snapshot := make(map[string]watchedFolderConfig, len(s.watchedFolders))
			for tid, cfg := range s.watchedFolders {
				if cfg.AutoEnabled {
					snapshot[tid] = cfg
				}
			}
			s.oauthMu.Unlock()
			for tid, cfg := range snapshot {
				s.runAutoWatchPass(ctx, tid, cfg)
			}
		}
	}
}

func (s *Server) runAutoWatchPass(ctx context.Context, tid string, cfg watchedFolderConfig) {
	if _, err := s.getValidYouTubeToken(ctx, tid); err != nil {
		return
	}

	// Enforce video-to-video cooldown gap between uploads
	s.oauthMu.Lock()
	last := s.lastUploadAt[tid]
	s.oauthMu.Unlock()
	if !last.IsZero() && time.Since(last) < minGapBetweenUploads {
		return
	}

	entries, err := os.ReadDir(cfg.FolderPath)
	if err != nil {
		return
	}

	type candidate struct {
		name      string
		category  string
		sortTime  time.Time
		seqIndex  int
		priority  int // 0 = today (highest), 1 = future
	}
	nowUTC := time.Now().UTC()
	var queue []candidate
	for _, ent := range entries {
		if ent.IsDir() || !isVideoFile(ent.Name()) || scheduling.HasTerminalStatusSuffix(ent.Name()) {
			continue
		}
		cat, _, schedUTC, cErr := classifyFileDate(ent.Name(), cfg.Timezone, nowUTC)
		if cErr != nil || (cat != "upload_today" && cat != "schedule_future") {
			continue
		}
		prio := 1
		if cat == "upload_today" {
			prio = 0
		}
		seq := 0
		if parsed, pErr := scheduling.ParseFilenameSchedule(ent.Name(), cfg.Timezone, "09:00", nowUTC); pErr == nil {
			seq = parsed.SequenceIndex
		}
		queue = append(queue, candidate{
			name:     ent.Name(),
			category: cat,
			sortTime: schedUTC,
			seqIndex: seq,
			priority: prio,
		})
	}
	if len(queue) == 0 {
		return
	}

	// Sort: Today first -> Future earliest date first -> sequence index -> filename
	sort.Slice(queue, func(i, j int) bool {
		if queue[i].priority != queue[j].priority {
			return queue[i].priority < queue[j].priority
		}
		if !queue[i].sortTime.Equal(queue[j].sortTime) {
			return queue[i].sortTime.Before(queue[j].sortTime)
		}
		if queue[i].seqIndex != queue[j].seqIndex {
			return queue[i].seqIndex < queue[j].seqIndex
		}
		return queue[i].name < queue[j].name
	})

	// Process ONE highest-priority video per pass, then respect the cooldown gap before the next
	next := queue[0]
	slog.Info("auto-watcher processing highest-priority video", "tenant", tid, "file", next.name, "category", next.category, "remaining_in_queue", len(queue)-1)
	res, _, pErr := s.processLocalVideo(ctx, tid, cfg.FolderPath, next.name, cfg.PrivacyStatus, cfg.Timezone, false)
	if pErr != nil {
		slog.Warn("auto-watcher upload failed", "file", next.name, "error", pErr)
		return
	}
	s.oauthMu.Lock()
	if s.lastUploadAt == nil {
		s.lastUploadAt = make(map[string]time.Time)
	}
	s.lastUploadAt[tid] = time.Now().UTC()
	s.oauthMu.Unlock()
	slog.Info("auto-watcher upload completed (waiting cooldown before next video)", "file", next.name, "youtube_url", res["youtube_url"], "cooldown", minGapBetweenUploads.String())
}

func (s *Server) handleUploadLocalFolderVideo(c *gin.Context) {
	var req struct {
		FolderPath    string `json:"folder_path" binding:"required"`
		Filename      string `json:"filename" binding:"required"`
		PrivacyStatus string `json:"privacy_status"`
		Timezone      string `json:"timezone"`
		ForceUpload   bool   `json:"force_upload"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	folder := strings.Trim(strings.TrimSpace(req.FolderPath), `"`)
	baseName := filepath.Base(req.Filename)
	res, status, err := s.processLocalVideo(c.Request.Context(), c.GetString(ctxTenantID), folder, baseName, req.PrivacyStatus, req.Timezone, req.ForceUpload)
	if err != nil {
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(status, res)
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
