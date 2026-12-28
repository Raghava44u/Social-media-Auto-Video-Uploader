package models

import "time"

// JobState represents the persistent video/publishing job state machine.
type JobState string

const (
	StateDetected               JobState = "DETECTED"
	StateWaitingForFileStability JobState = "WAITING_FOR_FILE_STABILITY"
	StateValidating             JobState = "VALIDATING"
	StateDuplicateCheck         JobState = "DUPLICATE_CHECK"
	StateCreditReserved         JobState = "CREDIT_RESERVED"
	StateExtractingContent      JobState = "EXTRACTING_CONTENT"
	StateTranscribing           JobState = "TRANSCRIBING"
	StateGeneratingMetadata     JobState = "GENERATING_METADATA"
	StateComplianceCheck        JobState = "COMPLIANCE_CHECK"
	StateReady                  JobState = "READY"
	StateQueued                 JobState = "QUEUED"
	StateUploading              JobState = "UPLOADING"
	StateUploadAccepted         JobState = "UPLOAD_ACCEPTED"
	StateScheduled              JobState = "SCHEDULED"
	StatePublished              JobState = "PUBLISHED"
	StateCompleted              JobState = "COMPLETED"

	// Exception / terminal states
	StateDuplicate              JobState = "DUPLICATE"
	StateReviewRequired         JobState = "REVIEW_REQUIRED"
	StateRetryPending           JobState = "RETRY_PENDING"
	StateAuthRequired           JobState = "AUTH_REQUIRED"
	StateQuotaPaused            JobState = "QUOTA_PAUSED"
	StateSubscriptionPaused     JobState = "SUBSCRIPTION_PAUSED"
	StateCancelled              JobState = "CANCELLED"
	StateFailed                 JobState = "FAILED"
	StateReconciliationRequired JobState = "RECONCILIATION_REQUIRED"
)

// ComplianceDecision represents Channel Protection Engine outcomes.
type ComplianceDecision string

const (
	CompliancePending ComplianceDecision = "PENDING"
	ComplianceGreen   ComplianceDecision = "GREEN"
	ComplianceYellow  ComplianceDecision = "YELLOW"
	ComplianceRed     ComplianceDecision = "RED"
)

type User struct {
	ID                 string     `json:"id"`
	Email              string     `json:"email"`
	FullName           string     `json:"full_name"`
	PasswordHash       string     `json:"-"`
	EmailVerified      bool       `json:"email_verified"`
	MFAEnabled         bool       `json:"mfa_enabled"`
	MFASecretEncrypted string     `json:"-"`
	Status             string     `json:"status"`
	LastLoginAt        *time.Time `json:"last_login_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Tenant struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	OwnerUserID      string    `json:"owner_user_id"`
	Status           string    `json:"status"`
	SuspensionReason string    `json:"suspension_reason,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type Plan struct {
	ID                   string `json:"id"`
	Code                 string `json:"code"`
	Name                 string `json:"name"`
	Description          string `json:"description"`
	PricePaise           int64  `json:"price_paise"`
	Currency             string `json:"currency"`
	BillingInterval      string `json:"billing_interval"`
	UniqueVideoCredits   int    `json:"unique_video_credits"`
	MaxAccountsPerPlat   int    `json:"max_accounts_per_platform"`
	MaxVideoDurationSec  int    `json:"max_video_duration_seconds"`
	MaxAITokensPerVideo  int    `json:"max_ai_tokens_per_video"`
}

type Subscription struct {
	ID                    string    `json:"id"`
	TenantID              string    `json:"tenant_id"`
	PlanCode              string    `json:"plan_code"`
	PlanName              string    `json:"plan_name"`
	Status                string    `json:"status"`
	RazorpaySubscriptionID string   `json:"razorpay_subscription_id,omitempty"`
	CurrentPeriodStart    time.Time `json:"current_period_start"`
	CurrentPeriodEnd      time.Time `json:"current_period_end"`
	UniqueVideoCredits    int       `json:"unique_video_credits"`
	ConsumedCredits       int       `json:"consumed_credits"`
	ReservedCredits       int       `json:"reserved_credits"`
	RemainingCredits      int       `json:"remaining_credits"`
}

type Device struct {
	ID                   string     `json:"id"`
	TenantID             string     `json:"tenant_id"`
	UserID               string     `json:"user_id"`
	DeviceName           string     `json:"device_name"`
	MachineFingerprint   string     `json:"machine_fingerprint"`
	OSVersion            string     `json:"os_version"`
	AppVersion           string     `json:"app_version"`
	Status               string     `json:"status"`
	MonitoredFoldersCount int       `json:"monitored_folders_count"`
	LastSeenAt           *time.Time `json:"last_seen_at,omitempty"`
	LastSyncAt           *time.Time `json:"last_sync_at,omitempty"`
}

type PublishingPreferences struct {
	TenantID                    string     `json:"tenant_id"`
	Timezone                    string     `json:"timezone"`
	DefaultPublishTime          string     `json:"default_publish_time"`
	SameDateIntervalMinutes     int        `json:"same_date_interval_minutes"`
	ReconciliationIntervalSec   int        `json:"reconciliation_interval_seconds"`
	AutoPublishEnabled          bool       `json:"auto_publish_enabled"`
	AutomationConsentAcceptedAt *time.Time `json:"automation_consent_accepted_at,omitempty"`
	ContentOwnershipConfirmed   bool       `json:"content_ownership_confirmed"`
	DefaultMadeForKids          bool       `json:"default_made_for_kids"`
	DefaultSyntheticContent     bool       `json:"default_synthetic_content"`
	MissedInstagramPolicy       string     `json:"missed_instagram_policy"`
	RetainTranscriptsHours      int        `json:"retain_transcripts_hours"`
}

type ConnectedAccount struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	Platform     string    `json:"platform"` // youtube | instagram
	ExternalID   string    `json:"external_id"`
	DisplayName  string    `json:"display_name"`
	AccountType  string    `json:"account_type,omitempty"`
	Status       string    `json:"status"`
	DailyUsage   int       `json:"daily_usage"`
	ConnectedAt  time.Time `json:"connected_at"`
}

type GeneratedMetadata struct {
	ContentSummary string            `json:"content_summary"`
	Language       string            `json:"language"`
	YouTube        YouTubeMetadata   `json:"youtube"`
	Instagram      InstagramMetadata `json:"instagram"`
	Compliance     ComplianceMeta    `json:"compliance"`
}

type YouTubeMetadata struct {
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	Hashtags           []string `json:"hashtags"`
	Tags               []string `json:"tags"`
	CategorySuggestion string   `json:"category_suggestion"`
	ThumbnailTimestamp float64  `json:"thumbnail_timestamp"`
}

type InstagramMetadata struct {
	Caption        string   `json:"caption"`
	Hashtags       []string `json:"hashtags"`
	CoverTimestamp float64  `json:"cover_timestamp"`
}

type ComplianceMeta struct {
	RiskLevel      string   `json:"risk_level"`
	Flags          []string `json:"flags"`
	RequiresReview bool     `json:"requires_review"`
}

type VideoJobView struct {
	ID                   string             `json:"id"`
	TenantID             string             `json:"tenant_id"`
	DeviceID             string             `json:"device_id,omitempty"`
	OriginalFilename     string             `json:"original_filename"`
	CurrentFilename      string             `json:"current_filename"`
	LocalFolderPath      string             `json:"local_folder_path"`
	FileSizeBytes        int64              `json:"file_size_bytes"`
	DurationSeconds      float64            `json:"duration_seconds"`
	Resolution           string             `json:"resolution"`
	SHA256Hash           string             `json:"sha256_hash"`
	ThumbnailDataURL     string             `json:"thumbnail_data_url,omitempty"`
	State                JobState           `json:"state"`
	DetectedAt           time.Time          `json:"detected_at"`
	ScheduledPublishAt   *time.Time         `json:"scheduled_publish_at,omitempty"`
	UploadProgressPct    int                `json:"upload_progress_pct"`
	UploadSpeedBps       int64              `json:"upload_speed_bps"`
	ETASeconds           int                `json:"eta_seconds"`
	YouTubeStatus        string             `json:"youtube_status"`
	YouTubeURL           string             `json:"youtube_url,omitempty"`
	InstagramStatus      string             `json:"instagram_status"`
	InstagramURL         string             `json:"instagram_url,omitempty"`
	GeneratedMetadata    GeneratedMetadata  `json:"generated_metadata"`
	ComplianceDecision   ComplianceDecision `json:"compliance_decision"`
	ComplianceReasons    []string           `json:"compliance_reasons"`
	FailureReason        string             `json:"failure_reason,omitempty"`
	RetryCount           int                `json:"retry_count"`
	UpdatedAt            time.Time          `json:"updated_at"`
}

type DashboardStats struct {
	TotalVideosInFolders   int        `json:"total_videos_in_folders"`
	NewlyDetected          int        `json:"newly_detected"`
	WaitingForProcessing   int        `json:"waiting_for_processing"`
	Transcribing           int        `json:"transcribing"`
	AnalyzingAI            int        `json:"analyzing_ai"`
	Uploading              int        `json:"uploading"`
	Scheduled              int        `json:"scheduled"`
	Uploaded               int        `json:"uploaded"`
	Published              int        `json:"published"`
	Failed                 int        `json:"failed"`
	DuplicatesPrevented    int        `json:"duplicates_prevented"`
	ReviewRequired         int        `json:"review_required"`
	RemainingCredits       int        `json:"remaining_credits"`
	NextScheduledPublishAt *time.Time `json:"next_scheduled_publish_at,omitempty"`
	YouTubeConnected       bool       `json:"youtube_connected"`
	InstagramConnected     bool       `json:"instagram_connected"`
	AgentStatus            string     `json:"agent_status"`
	LastSyncAt             *time.Time `json:"last_sync_at,omitempty"`
}

type PaymentRecord struct {
	ID                string     `json:"id"`
	TenantID          string     `json:"tenant_id"`
	RazorpayOrderID   string     `json:"razorpay_order_id"`
	RazorpayPaymentID string     `json:"razorpay_payment_id"`
	AmountPaise       int64      `json:"amount_paise"`
	FeePaise          int64      `json:"fee_paise"`
	Status            string     `json:"status"`
	Method            string     `json:"method"`
	ReceiptNumber     string     `json:"receipt_number"`
	PaidAt            *time.Time `json:"paid_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type OperatingExpense struct {
	ID          string    `json:"id"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	AmountPaise int64     `json:"amount_paise"`
	ExpenseDate string    `json:"expense_date"`
	CreatedAt   time.Time `json:"created_at"`
}

type ApplicationRelease struct {
	Version        string    `json:"version"`
	Platform       string    `json:"platform"`
	Filename       string    `json:"filename"`
	SizeBytes      int64     `json:"size_bytes"`
	SHA256Checksum string    `json:"sha256_checksum"`
	CodeSigned     bool      `json:"code_signed"`
	DownloadURL    string    `json:"download_url"`
	Changelog      string    `json:"changelog"`
	ReleasedAt     time.Time `json:"released_at"`
}
