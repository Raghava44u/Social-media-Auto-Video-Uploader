package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/analytics"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/models"
)

// MemoryStore is a thread-safe, tenant-isolated in-memory store for unit/integration tests and local dev without Postgres.
type MemoryStore struct {
	mu               sync.RWMutex
	plans            []models.Plan
	latestRelease    models.ApplicationRelease
	users            map[string]*models.User
	usersByEmail     map[string]string
	userTenant       map[string]string
	userRole         map[string]string
	tenants          map[string]*models.Tenant
	devices          map[string]map[string]models.Device
	preferences      map[string]models.PublishingPreferences
	accounts         map[string]map[string]models.ConnectedAccount
	videoJobs        map[string]map[string]models.VideoJobView
	pubRecords       map[string]bool // tenant|platform|account|sha256
	subscriptions    map[string]*models.Subscription
	payments         map[string][]models.PaymentRecord
	webhookEvents    map[string]bool
	aiCosts          map[string]int64
	aiRequestsCount  int
	expenses         []models.OperatingExpense
	auditLogs        []map[string]interface{}
	notifications    map[string][]map[string]interface{}
	killSwitches     map[string]bool
	monthlyTarget    int64
}

// NewMemoryStore initializes a seeded MemoryStore.
func NewMemoryStore() *MemoryStore {
	now := time.Now().UTC()
	return &MemoryStore{
		plans: []models.Plan{
			{ID: "free_trial", Code: "free_trial", Name: "Free Trial", Description: "Try automated video publishing with 3 unique videos", PricePaise: 0, Currency: "INR", BillingInterval: "trial", UniqueVideoCredits: 3, MaxAccountsPerPlat: 1, MaxVideoDurationSec: 600, MaxAITokensPerVideo: 3000},
			{ID: "starter", Code: "starter", Name: "Starter", Description: "15 unique videos per month with YouTube & Instagram automation", PricePaise: 4900, Currency: "INR", BillingInterval: "monthly", UniqueVideoCredits: 15, MaxAccountsPerPlat: 1, MaxVideoDurationSec: 1800, MaxAITokensPerVideo: 4000},
			{ID: "creator", Code: "creator", Name: "Creator", Description: "40 unique videos per month and 2 accounts per platform", PricePaise: 9900, Currency: "INR", BillingInterval: "monthly", UniqueVideoCredits: 40, MaxAccountsPerPlat: 2, MaxVideoDurationSec: 3600, MaxAITokensPerVideo: 5000},
			{ID: "pro", Code: "pro", Name: "Pro", Description: "100 unique videos per month and 5 accounts per platform", PricePaise: 19900, Currency: "INR", BillingInterval: "monthly", UniqueVideoCredits: 100, MaxAccountsPerPlat: 5, MaxVideoDurationSec: 7200, MaxAITokensPerVideo: 6000},
		},
		latestRelease: models.ApplicationRelease{
			Version:        "1.0.0",
			Platform:       "windows-x64",
			Filename:       "Social-Media-Auto-Video-Uploader-Setup-x64.exe",
			SizeBytes:      48234496,
			SHA256Checksum: "pending-release-build",
			CodeSigned:     false,
			DownloadURL:    "https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest/download/Social-Media-Auto-Video-Uploader-Setup-x64.exe",
			Changelog:      "Initial v1.0.0 release with YouTube, YouTube Shorts, and Instagram Reels automation.",
			ReleasedAt:     now,
		},
		users:         make(map[string]*models.User),
		usersByEmail:  make(map[string]string),
		userTenant:    make(map[string]string),
		userRole:      make(map[string]string),
		tenants:       make(map[string]*models.Tenant),
		devices:       make(map[string]map[string]models.Device),
		preferences:   make(map[string]models.PublishingPreferences),
		accounts:      make(map[string]map[string]models.ConnectedAccount),
		videoJobs:     make(map[string]map[string]models.VideoJobView),
		pubRecords:    make(map[string]bool),
		subscriptions: make(map[string]*models.Subscription),
		payments:      make(map[string][]models.PaymentRecord),
		webhookEvents: make(map[string]bool),
		aiCosts:       make(map[string]int64),
		notifications: make(map[string][]map[string]interface{}),
		killSwitches: map[string]bool{
			"global_publishing": false,
			"youtube":           false,
			"instagram":         false,
			"ai_processing":     false,
		},
		monthlyTarget: 1000000,
	}
}

func (s *MemoryStore) ListPlans(ctx context.Context) ([]models.Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]models.Plan, len(s.plans))
	copy(out, s.plans)
	return out, nil
}

func (s *MemoryStore) GetLatestRelease(ctx context.Context) (*models.ApplicationRelease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rel := s.latestRelease
	return &rel, nil
}

func (s *MemoryStore) CreateCustomerAndTenant(ctx context.Context, email, fullName, passwordHash, tenantName string) (*models.User, *models.Tenant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	email = strings.ToLower(strings.TrimSpace(email))
	if _, exists := s.usersByEmail[email]; exists {
		return nil, nil, ErrDuplicate
	}
	now := time.Now().UTC()
	uid := uuid.NewString()
	tid := uuid.NewString()

	u := &models.User{
		ID:            uid,
		Email:         email,
		FullName:      fullName,
		PasswordHash:  passwordHash,
		EmailVerified: false,
		Status:        "active",
		CreatedAt:     now,
	}
	if tenantName == "" {
		tenantName = fullName + "'s Workspace"
	}
	t := &models.Tenant{
		ID:          tid,
		Name:        tenantName,
		Slug:        strings.ReplaceAll(strings.ToLower(uid[:8]), "-", ""),
		OwnerUserID: uid,
		Status:      "active",
		CreatedAt:   now,
	}
	s.users[uid] = u
	s.usersByEmail[email] = uid
	s.userTenant[uid] = tid
	s.userRole[uid] = "customer"
	s.tenants[tid] = t
	s.devices[tid] = make(map[string]models.Device)
	s.accounts[tid] = make(map[string]models.ConnectedAccount)
	s.videoJobs[tid] = make(map[string]models.VideoJobView)
	s.preferences[tid] = models.PublishingPreferences{
		TenantID:                  tid,
		Timezone:                  "Asia/Kolkata",
		DefaultPublishTime:        "18:00",
		SameDateIntervalMinutes:   3,
		ReconciliationIntervalSec: 60,
		AutoPublishEnabled:        false,
		MissedInstagramPolicy:     "require_review",
		RetainTranscriptsHours:    24,
	}
	s.subscriptions[tid] = &models.Subscription{
		ID:                 uuid.NewString(),
		TenantID:           tid,
		PlanCode:           "free_trial",
		PlanName:           "Free Trial",
		Status:             "trialing",
		CurrentPeriodStart: now,
		CurrentPeriodEnd:   now.Add(30 * 24 * time.Hour),
		UniqueVideoCredits: 3,
		RemainingCredits:   3,
	}
	return u, t, nil
}

func (s *MemoryStore) GetUserByEmail(ctx context.Context, email string) (*models.User, string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	uid, ok := s.usersByEmail[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return nil, "", "", ErrNotFound
	}
	u := *s.users[uid]
	return &u, s.userTenant[uid], s.userRole[uid], nil
}

func (s *MemoryStore) GetUserByID(ctx context.Context, userID string) (*models.User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[userID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (s *MemoryStore) UpdateUserMFA(ctx context.Context, userID, encryptedSecret string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[userID]
	if !ok {
		return ErrNotFound
	}
	u.MFASecretEncrypted = encryptedSecret
	u.MFAEnabled = enabled
	return nil
}

func (s *MemoryStore) CreateSuperAdmin(ctx context.Context, email, fullName, passwordHash string) (*models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	email = strings.ToLower(strings.TrimSpace(email))
	if _, exists := s.usersByEmail[email]; exists {
		return nil, ErrDuplicate
	}
	uid := uuid.NewString()
	u := &models.User{
		ID:            uid,
		Email:         email,
		FullName:      fullName,
		PasswordHash:  passwordHash,
		EmailVerified: true,
		Status:        "active",
		CreatedAt:     time.Now().UTC(),
	}
	s.users[uid] = u
	s.usersByEmail[email] = uid
	s.userRole[uid] = "super_admin"
	return u, nil
}

func (s *MemoryStore) UpsertDevice(ctx context.Context, d models.Device) (*models.Device, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tenants[d.TenantID]; !ok {
		return nil, ErrNotFound
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	d.LastSeenAt = &now
	d.LastSyncAt = &now
	if d.Status == "" {
		d.Status = "online"
	}
	s.devices[d.TenantID][d.MachineFingerprint] = d
	return &d, nil
}

func (s *MemoryStore) ListDevices(ctx context.Context, tenantID string) ([]models.Device, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []models.Device
	for _, d := range s.devices[tenantID] {
		out = append(out, d)
	}
	return out, nil
}

func (s *MemoryStore) GetPreferences(ctx context.Context, tenantID string) (*models.PublishingPreferences, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.preferences[tenantID]
	if !ok {
		return nil, ErrNotFound
	}
	return &p, nil
}

func (s *MemoryStore) UpdatePreferences(ctx context.Context, tenantID string, prefs models.PublishingPreferences) (*models.PublishingPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tenants[tenantID]; !ok {
		return nil, ErrNotFound
	}
	prefs.TenantID = tenantID
	if prefs.SameDateIntervalMinutes < 2 {
		prefs.SameDateIntervalMinutes = 2
	}
	if prefs.ReconciliationIntervalSec < 15 {
		prefs.ReconciliationIntervalSec = 15
	}
	s.preferences[tenantID] = prefs
	return &prefs, nil
}

func (s *MemoryStore) ListConnectedAccounts(ctx context.Context, tenantID string) ([]models.ConnectedAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []models.ConnectedAccount
	for _, a := range s.accounts[tenantID] {
		out = append(out, a)
	}
	return out, nil
}

func (s *MemoryStore) UpsertConnectedAccount(ctx context.Context, acc models.ConnectedAccount) (*models.ConnectedAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tenants[acc.TenantID]; !ok {
		return nil, ErrNotFound
	}
	if acc.ID == "" {
		acc.ID = uuid.NewString()
	}
	if acc.ConnectedAt.IsZero() {
		acc.ConnectedAt = time.Now().UTC()
	}
	if acc.Status == "" {
		acc.Status = "connected"
	}
	s.accounts[acc.TenantID][acc.ID] = acc
	return &acc, nil
}

func (s *MemoryStore) DisconnectAccount(ctx context.Context, tenantID, accountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	accs, ok := s.accounts[tenantID]
	if !ok {
		return ErrNotFound
	}
	acc, exists := accs[accountID]
	if !exists {
		// Check if it exists in another tenant to return ErrForbidden
		for tid, other := range s.accounts {
			if tid != tenantID {
				if _, found := other[accountID]; found {
					return ErrForbidden
				}
			}
		}
		return ErrNotFound
	}
	acc.Status = "disconnected"
	accs[accountID] = acc
	return nil
}

func (s *MemoryStore) SyncVideoJob(ctx context.Context, tenantID string, job models.VideoJobView) (*models.VideoJobView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tenants[tenantID]; !ok {
		return nil, ErrNotFound
	}
	if job.ID == "" {
		job.ID = uuid.NewString()
	}
	job.TenantID = tenantID
	job.UpdatedAt = time.Now().UTC()
	if job.DetectedAt.IsZero() {
		job.DetectedAt = job.UpdatedAt
	}
	s.videoJobs[tenantID][job.ID] = job
	return &job, nil
}

func (s *MemoryStore) ListVideoJobs(ctx context.Context, tenantID string, filter VideoFilter) ([]models.VideoJobView, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var items []models.VideoJobView
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	for _, j := range s.videoJobs[tenantID] {
		if filter.State != "" && string(j.State) != filter.State {
			continue
		}
		if search != "" {
			hay := strings.ToLower(j.OriginalFilename + " " + j.CurrentFilename + " " + j.GeneratedMetadata.YouTube.Title + " " + j.GeneratedMetadata.Instagram.Caption)
			if !strings.Contains(hay, search) {
				continue
			}
		}
		items = append(items, j)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].DetectedAt.After(items[j].DetectedAt)
	})
	total := len(items)
	if filter.Offset > 0 {
		if filter.Offset >= len(items) {
			return []models.VideoJobView{}, total, nil
		}
		items = items[filter.Offset:]
	}
	if filter.Limit > 0 && len(items) > filter.Limit {
		items = items[:filter.Limit]
	}
	return items, total, nil
}

func (s *MemoryStore) GetVideoJob(ctx context.Context, tenantID, jobID string) (*models.VideoJobView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if j, ok := s.videoJobs[tenantID][jobID]; ok {
		return &j, nil
	}
	for tid, m := range s.videoJobs {
		if tid != tenantID {
			if _, exists := m[jobID]; exists {
				return nil, ErrForbidden
			}
		}
	}
	return nil, ErrNotFound
}

func (s *MemoryStore) UpdateVideoMetadata(ctx context.Context, tenantID, jobID string, meta models.GeneratedMetadata) (*models.VideoJobView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.videoJobs[tenantID][jobID]
	if !ok {
		for tid, m := range s.videoJobs {
			if tid != tenantID {
				if _, exists := m[jobID]; exists {
					return nil, ErrForbidden
				}
			}
		}
		return nil, ErrNotFound
	}
	j.GeneratedMetadata = meta
	j.UpdatedAt = time.Now().UTC()
	s.videoJobs[tenantID][jobID] = j
	return &j, nil
}

func (s *MemoryStore) UpdateVideoJobState(ctx context.Context, tenantID, jobID string, newState models.JobState, reason string) (*models.VideoJobView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.videoJobs[tenantID][jobID]
	if !ok {
		for tid, m := range s.videoJobs {
			if tid != tenantID {
				if _, exists := m[jobID]; exists {
					return nil, ErrForbidden
				}
			}
		}
		return nil, ErrNotFound
	}
	j.State = newState
	if reason != "" {
		j.FailureReason = reason
	}
	j.UpdatedAt = time.Now().UTC()
	s.videoJobs[tenantID][jobID] = j
	return &j, nil
}

func (s *MemoryStore) RescheduleVideoJob(ctx context.Context, tenantID, jobID string, publishAt time.Time) (*models.VideoJobView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.videoJobs[tenantID][jobID]
	if !ok {
		return nil, ErrNotFound
	}
	utc := publishAt.UTC()
	j.ScheduledPublishAt = &utc
	j.State = models.StateQueued
	j.UpdatedAt = time.Now().UTC()
	s.videoJobs[tenantID][jobID] = j
	return &j, nil
}

func (s *MemoryStore) CheckDuplicate(ctx context.Context, tenantID, platform, destinationAccountID, sha256Hash string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key := fmt.Sprintf("%s|%s|%s|%s", tenantID, platform, destinationAccountID, sha256Hash)
	return s.pubRecords[key], nil
}

func (s *MemoryStore) RecordPublication(ctx context.Context, tenantID, platform, destinationAccountID, sha256Hash, mediaID, publishURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fmt.Sprintf("%s|%s|%s|%s", tenantID, platform, destinationAccountID, sha256Hash)
	if s.pubRecords[key] {
		return ErrDuplicate
	}
	s.pubRecords[key] = true
	return nil
}

func (s *MemoryStore) ReserveCredit(ctx context.Context, tenantID, jobID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subscriptions[tenantID]
	if !ok {
		return ErrNotFound
	}
	if sub.RemainingCredits <= 0 {
		return ErrInsufficientCredit
	}
	sub.ReservedCredits++
	sub.RemainingCredits--
	return nil
}

func (s *MemoryStore) ConsumeCredit(ctx context.Context, tenantID, jobID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subscriptions[tenantID]
	if !ok {
		return ErrNotFound
	}
	if sub.ReservedCredits > 0 {
		sub.ReservedCredits--
	}
	sub.ConsumedCredits++
	return nil
}

func (s *MemoryStore) GetDashboardStats(ctx context.Context, tenantID string) (*models.DashboardStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stats := &models.DashboardStats{AgentStatus: "offline"}
	for _, j := range s.videoJobs[tenantID] {
		stats.TotalVideosInFolders++
		switch j.State {
		case models.StateDetected, models.StateWaitingForFileStability:
			stats.NewlyDetected++
		case models.StateValidating, models.StateDuplicateCheck, models.StateCreditReserved, models.StateQueued, models.StateReady:
			stats.WaitingForProcessing++
		case models.StateTranscribing, models.StateExtractingContent:
			stats.Transcribing++
		case models.StateGeneratingMetadata, models.StateComplianceCheck:
			stats.AnalyzingAI++
		case models.StateUploading:
			stats.Uploading++
		case models.StateScheduled:
			stats.Scheduled++
		case models.StateUploadAccepted:
			stats.Uploaded++
		case models.StatePublished, models.StateCompleted:
			stats.Published++
		case models.StateFailed:
			stats.Failed++
		case models.StateDuplicate:
			stats.DuplicatesPrevented++
		case models.StateReviewRequired:
			stats.ReviewRequired++
		}
		if j.ScheduledPublishAt != nil && (j.State == models.StateScheduled || j.State == models.StateQueued) {
			if stats.NextScheduledPublishAt == nil || j.ScheduledPublishAt.Before(*stats.NextScheduledPublishAt) {
				t := *j.ScheduledPublishAt
				stats.NextScheduledPublishAt = &t
			}
		}
	}
	if sub, ok := s.subscriptions[tenantID]; ok {
		stats.RemainingCredits = sub.RemainingCredits
	}
	for _, acc := range s.accounts[tenantID] {
		if acc.Status == "connected" {
			if acc.Platform == "youtube" {
				stats.YouTubeConnected = true
			} else if acc.Platform == "instagram" {
				stats.InstagramConnected = true
			}
		}
	}
	for _, d := range s.devices[tenantID] {
		if d.Status == "online" {
			stats.AgentStatus = "online"
		}
		if d.LastSyncAt != nil && (stats.LastSyncAt == nil || d.LastSyncAt.After(*stats.LastSyncAt)) {
			t := *d.LastSyncAt
			stats.LastSyncAt = &t
		}
	}
	return stats, nil
}

func (s *MemoryStore) GetSubscription(ctx context.Context, tenantID string) (*models.Subscription, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sub, ok := s.subscriptions[tenantID]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *sub
	return &cp, nil
}

func (s *MemoryStore) ActivateSubscription(ctx context.Context, tenantID, planCode, razorpaySubID string) (*models.Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var targetPlan *models.Plan
	for i := range s.plans {
		if s.plans[i].Code == planCode {
			targetPlan = &s.plans[i]
			break
		}
	}
	if targetPlan == nil {
		return nil, ErrNotFound
	}
	now := time.Now().UTC()
	sub := &models.Subscription{
		ID:                     uuid.NewString(),
		TenantID:               tenantID,
		PlanCode:               targetPlan.Code,
		PlanName:               targetPlan.Name,
		Status:                 "active",
		RazorpaySubscriptionID: razorpaySubID,
		CurrentPeriodStart:     now,
		CurrentPeriodEnd:       now.Add(30 * 24 * time.Hour),
		UniqueVideoCredits:     targetPlan.UniqueVideoCredits,
		RemainingCredits:       targetPlan.UniqueVideoCredits,
	}
	s.subscriptions[tenantID] = sub
	return sub, nil
}

func (s *MemoryStore) RecordPayment(ctx context.Context, p models.PaymentRecord) (*models.PaymentRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	s.payments[p.TenantID] = append(s.payments[p.TenantID], p)
	return &p, nil
}

func (s *MemoryStore) ListPayments(ctx context.Context, tenantID string) ([]models.PaymentRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := s.payments[tenantID]
	out := make([]models.PaymentRecord, len(items))
	copy(out, items)
	return out, nil
}

func (s *MemoryStore) RecordWebhookEventIdempotent(ctx context.Context, eventID, eventType string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.webhookEvents[eventID] {
		return false, nil // already processed
	}
	s.webhookEvents[eventID] = true
	return true, nil
}

func (s *MemoryStore) RecordAIUsage(ctx context.Context, tenantID, jobID, modelName, reqID string, inTok, cachedTok, outTok, imgUnits int, costPaise int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aiCosts[tenantID] += costPaise
	s.aiRequestsCount++
	return nil
}

func (s *MemoryStore) AddAuditLog(ctx context.Context, tenantID, actorUserID, action, resourceType, resourceID, ip string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditLogs = append(s.auditLogs, map[string]interface{}{
		"id":            uuid.NewString(),
		"tenant_id":     tenantID,
		"actor_user_id": actorUserID,
		"action":        action,
		"resource_type": resourceType,
		"resource_id":   resourceID,
		"ip_address":    ip,
		"created_at":    time.Now().UTC(),
	})
	return nil
}

func (s *MemoryStore) ListNotifications(ctx context.Context, tenantID string) ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := s.notifications[tenantID]
	if items == nil {
		return []map[string]interface{}{}, nil
	}
	return items, nil
}

func (s *MemoryStore) GetProfitSummary(ctx context.Context) analytics.ProfitSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var gross, fees, aiExp, hosting, storage, notif, other int64
	for _, list := range s.payments {
		for _, p := range list {
			if p.Status == "captured" {
				gross += p.AmountPaise
				fees += p.FeePaise
			}
		}
	}
	for _, c := range s.aiCosts {
		aiExp += c
	}
	for _, e := range s.expenses {
		switch e.Category {
		case "hosting":
			hosting += e.AmountPaise
		case "storage":
			storage += e.AmountPaise
		case "notifications":
			notif += e.AmountPaise
		case "payment_fees":
			fees += e.AmountPaise
		default:
			other += e.AmountPaise
		}
	}
	return analytics.CalculateProfit(analytics.ProfitInput{
		GrossRevenuePaise:        gross,
		PaymentFeesPaise:         fees,
		AIExpensesPaise:          aiExp,
		HostingExpensesPaise:     hosting,
		StorageExpensesPaise:     storage,
		NotificationExpensePaise: notif,
		OtherExpensesPaise:       other,
		MonthlyTargetPaise:       s.monthlyTarget,
	})
}

func (s *MemoryStore) GetAdminOverview(ctx context.Context) (map[string]interface{}, error) {
	profit := s.GetProfitSummary(ctx)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var activeSubs, trialSubs, totalVideos, ytCount, igCount, failedCount, dupCount int
	for _, sub := range s.subscriptions {
		if sub.Status == "active" {
			activeSubs++
		} else if sub.Status == "trialing" {
			trialSubs++
		}
	}
	for _, m := range s.videoJobs {
		for _, j := range m {
			totalVideos++
			if j.YouTubeStatus == "published" || j.YouTubeStatus == "scheduled" {
				ytCount++
			}
			if j.InstagramStatus == "published" {
				igCount++
			}
			if j.State == models.StateFailed {
				failedCount++
			}
			if j.State == models.StateDuplicate {
				dupCount++
			}
		}
	}
	return map[string]interface{}{
		"total_users":          len(s.users),
		"total_tenants":        len(s.tenants),
		"paying_customers":     activeSubs,
		"free_trial_customers": trialSubs,
		"total_videos":         totalVideos,
		"youtube_publications": ytCount,
		"instagram_publications": igCount,
		"failed_publications":  failedCount,
		"duplicates_prevented": dupCount,
		"ai_requests_count":    s.aiRequestsCount,
		"profit_summary":       profit,
		"kill_switches":        s.killSwitches,
	}, nil
}

func (s *MemoryStore) ListAllTenants(ctx context.Context) ([]map[string]interface{}, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []map[string]interface{}
	for tid, t := range s.tenants {
		sub := s.subscriptions[tid]
		var paid int64
		for _, p := range s.payments[tid] {
			if p.Status == "captured" {
				paid += p.AmountPaise
			}
		}
		aiExp := s.aiCosts[tid]
		tp := analytics.EvaluateTenantProfitability(tid, paid, aiExp)
		out = append(out, map[string]interface{}{
			"tenant_id":          tid,
			"name":               t.Name,
			"status":             t.Status,
			"created_at":         t.CreatedAt,
			"subscription":       sub,
			"total_paid_paise":   paid,
			"ai_expense_paise":   aiExp,
			"profitability":      tp,
			"connected_accounts": len(s.accounts[tid]),
			"videos_count":       len(s.videoJobs[tid]),
		})
	}
	return out, nil
}

func (s *MemoryStore) SuspendTenant(ctx context.Context, tenantID, reason, adminUserID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tenants[tenantID]
	if !ok {
		return ErrNotFound
	}
	t.Status = "suspended"
	t.SuspensionReason = reason
	return nil
}

func (s *MemoryStore) ReactivateTenant(ctx context.Context, tenantID, adminUserID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tenants[tenantID]
	if !ok {
		return ErrNotFound
	}
	t.Status = "active"
	t.SuspensionReason = ""
	return nil
}

func (s *MemoryStore) AdjustTenantCredits(ctx context.Context, tenantID string, delta int, reason, adminUserID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subscriptions[tenantID]
	if !ok {
		return ErrNotFound
	}
	sub.RemainingCredits += delta
	if sub.RemainingCredits < 0 {
		sub.RemainingCredits = 0
	}
	return nil
}

func (s *MemoryStore) AddOperatingExpense(ctx context.Context, exp models.OperatingExpense) (*models.OperatingExpense, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp.ID == "" {
		exp.ID = uuid.NewString()
	}
	if exp.CreatedAt.IsZero() {
		exp.CreatedAt = time.Now().UTC()
	}
	s.expenses = append(s.expenses, exp)
	return &exp, nil
}

func (s *MemoryStore) ListOperatingExpenses(ctx context.Context) ([]models.OperatingExpense, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]models.OperatingExpense, len(s.expenses))
	copy(out, s.expenses)
	return out, nil
}

func (s *MemoryStore) GetKillSwitches(ctx context.Context) (map[string]bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]bool, len(s.killSwitches))
	for k, v := range s.killSwitches {
		cp[k] = v
	}
	return cp, nil
}

func (s *MemoryStore) SetKillSwitch(ctx context.Context, key string, enabled bool, adminUserID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.killSwitches[key] = enabled
	return nil
}
