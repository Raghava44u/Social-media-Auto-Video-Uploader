package store

import (
	"context"
	"errors"
	"time"

	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/analytics"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/models"
)

var (
	ErrNotFound          = errors.New("record not found")
	ErrForbidden         = errors.New("tenant access denied")
	ErrDuplicate         = errors.New("duplicate record")
	ErrInsufficientCredit = errors.New("insufficient subscription credits")
)

// VideoFilter defines query parameters for listing tenant video jobs.
type VideoFilter struct {
	Search string
	State  string
	SortBy string
	Limit  int
	Offset int
}

// Store defines the persistence contract with strict tenant isolation.
type Store interface {
	// Public
	ListPlans(ctx context.Context) ([]models.Plan, error)
	GetLatestRelease(ctx context.Context) (*models.ApplicationRelease, error)

	// Auth & Users
	CreateCustomerAndTenant(ctx context.Context, email, fullName, passwordHash, tenantName string) (*models.User, *models.Tenant, error)
	GetUserByEmail(ctx context.Context, email string) (*models.User, string, string, error) // user, tenantID, role, err
	GetUserByID(ctx context.Context, userID string) (*models.User, error)
	UpdateUserMFA(ctx context.Context, userID, encryptedSecret string, enabled bool) error
	CreateSuperAdmin(ctx context.Context, email, fullName, passwordHash string) (*models.User, error)

	// Devices
	UpsertDevice(ctx context.Context, d models.Device) (*models.Device, error)
	ListDevices(ctx context.Context, tenantID string) ([]models.Device, error)

	// Preferences & Accounts
	GetPreferences(ctx context.Context, tenantID string) (*models.PublishingPreferences, error)
	UpdatePreferences(ctx context.Context, tenantID string, prefs models.PublishingPreferences) (*models.PublishingPreferences, error)
	ListConnectedAccounts(ctx context.Context, tenantID string) ([]models.ConnectedAccount, error)
	UpsertConnectedAccount(ctx context.Context, acc models.ConnectedAccount) (*models.ConnectedAccount, error)
	DisconnectAccount(ctx context.Context, tenantID, accountID string) error

	// Videos, Jobs, Duplicate Prevention & Credits
	SyncVideoJob(ctx context.Context, tenantID string, job models.VideoJobView) (*models.VideoJobView, error)
	ListVideoJobs(ctx context.Context, tenantID string, filter VideoFilter) ([]models.VideoJobView, int, error)
	GetVideoJob(ctx context.Context, tenantID, jobID string) (*models.VideoJobView, error)
	UpdateVideoMetadata(ctx context.Context, tenantID, jobID string, meta models.GeneratedMetadata) (*models.VideoJobView, error)
	UpdateVideoJobState(ctx context.Context, tenantID, jobID string, newState models.JobState, reason string) (*models.VideoJobView, error)
	RescheduleVideoJob(ctx context.Context, tenantID, jobID string, publishAt time.Time) (*models.VideoJobView, error)
	CheckDuplicate(ctx context.Context, tenantID, platform, destinationAccountID, sha256Hash string) (bool, error)
	RecordPublication(ctx context.Context, tenantID, platform, destinationAccountID, sha256Hash, mediaID, publishURL string) error
	ReserveCredit(ctx context.Context, tenantID, jobID string) error
	ConsumeCredit(ctx context.Context, tenantID, jobID string) error

	// Dashboard & Subscriptions
	GetDashboardStats(ctx context.Context, tenantID string) (*models.DashboardStats, error)
	GetSubscription(ctx context.Context, tenantID string) (*models.Subscription, error)
	ActivateSubscription(ctx context.Context, tenantID, planCode, razorpaySubID string) (*models.Subscription, error)

	// Billing & Webhooks
	RecordPayment(ctx context.Context, p models.PaymentRecord) (*models.PaymentRecord, error)
	ListPayments(ctx context.Context, tenantID string) ([]models.PaymentRecord, error)
	RecordWebhookEventIdempotent(ctx context.Context, eventID, eventType string) (bool, error)

	// AI Usage
	RecordAIUsage(ctx context.Context, tenantID, jobID, modelName, reqID string, inTok, cachedTok, outTok, imgUnits int, costPaise int64) error

	// Audit & Notifications
	AddAuditLog(ctx context.Context, tenantID, actorUserID, action, resourceType, resourceID, ip string) error
	ListNotifications(ctx context.Context, tenantID string) ([]map[string]interface{}, error)

	// Super Admin
	GetAdminOverview(ctx context.Context) (map[string]interface{}, error)
	ListAllTenants(ctx context.Context) ([]map[string]interface{}, error)
	SuspendTenant(ctx context.Context, tenantID, reason, adminUserID string) error
	ReactivateTenant(ctx context.Context, tenantID, adminUserID string) error
	AdjustTenantCredits(ctx context.Context, tenantID string, delta int, reason, adminUserID string) error
	AddOperatingExpense(ctx context.Context, exp models.OperatingExpense) (*models.OperatingExpense, error)
	ListOperatingExpenses(ctx context.Context) ([]models.OperatingExpense, error)
	GetKillSwitches(ctx context.Context) (map[string]bool, error)
	SetKillSwitch(ctx context.Context, key string, enabled bool, adminUserID string) error
	GetProfitSummary(ctx context.Context) analytics.ProfitSummary
}
