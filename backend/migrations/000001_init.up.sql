-- 000001_init.up.sql
-- Multi-tenant PostgreSQL schema for Social Media Auto Video Uploader
-- All timestamps are stored in UTC (TIMESTAMPTZ).
-- Monetary amounts are stored in integer paise (BIGINT).

CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- 1. Roles
CREATE TABLE roles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Users
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    email_verification_token TEXT,
    password_reset_token TEXT,
    password_reset_expires_at TIMESTAMPTZ,
    mfa_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    mfa_secret_encrypted TEXT,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    last_login_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_users_email ON users(email);

-- 3. Tenants
CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    owner_user_id UUID NOT NULL REFERENCES users(id),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'deleted')),
    suspension_reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_tenants_owner ON tenants(owner_user_id);

-- 4. Tenant Memberships
CREATE TABLE tenant_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id TEXT NOT NULL REFERENCES roles(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, user_id)
);
CREATE INDEX idx_tenant_memberships_user ON tenant_memberships(user_id);
CREATE INDEX idx_tenant_memberships_tenant ON tenant_memberships(tenant_id);

-- 5. Sessions
CREATE TABLE sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    tenant_id UUID REFERENCES tenants(id) ON DELETE CASCADE,
    refresh_token_hash TEXT NOT NULL UNIQUE,
    user_agent TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    mfa_verified BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

-- 6. Devices (Windows desktop agents)
CREATE TABLE devices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_name TEXT NOT NULL,
    machine_fingerprint TEXT NOT NULL,
    os_version TEXT NOT NULL DEFAULT 'Windows 10/11 x64',
    app_version TEXT NOT NULL DEFAULT '1.0.0',
    status TEXT NOT NULL DEFAULT 'offline' CHECK (status IN ('online', 'offline', 'disconnected')),
    monitored_folders_count INT NOT NULL DEFAULT 0,
    last_seen_at TIMESTAMPTZ,
    last_sync_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, machine_fingerprint)
);
CREATE INDEX idx_devices_tenant ON devices(tenant_id);

-- 7. Plans & Plan Versions
CREATE TABLE plans (
    id TEXT PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE plan_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id TEXT NOT NULL REFERENCES plans(id) ON DELETE CASCADE,
    version INT NOT NULL DEFAULT 1,
    price_paise BIGINT NOT NULL CHECK (price_paise >= 0),
    currency TEXT NOT NULL DEFAULT 'INR',
    billing_interval TEXT NOT NULL CHECK (billing_interval IN ('trial', 'monthly', 'yearly')),
    unique_video_credits INT NOT NULL CHECK (unique_video_credits > 0),
    max_accounts_per_platform INT NOT NULL DEFAULT 1,
    max_video_duration_seconds INT NOT NULL DEFAULT 3600,
    max_ai_tokens_per_video INT NOT NULL DEFAULT 4000,
    razorpay_plan_id TEXT,
    is_current BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (plan_id, version)
);

-- 8. Subscriptions & Entitlements
CREATE TABLE subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    plan_version_id UUID NOT NULL REFERENCES plan_versions(id),
    status TEXT NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'cancelled', 'expired', 'paused')),
    razorpay_subscription_id TEXT UNIQUE,
    current_period_start TIMESTAMPTZ NOT NULL,
    current_period_end TIMESTAMPTZ NOT NULL,
    cancel_at_period_end BOOLEAN NOT NULL DEFAULT FALSE,
    cancelled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_subscriptions_tenant ON subscriptions(tenant_id);

CREATE TABLE subscription_entitlements (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
    unique_video_credits_limit INT NOT NULL,
    max_accounts_per_platform INT NOT NULL,
    max_video_duration_seconds INT NOT NULL,
    max_ai_tokens_per_video INT NOT NULL,
    effective_from TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    effective_until TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_entitlements_tenant ON subscription_entitlements(tenant_id);

-- 9. Payments, Payment Events & Refunds
CREATE TABLE payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subscription_id UUID REFERENCES subscriptions(id),
    razorpay_order_id TEXT,
    razorpay_payment_id TEXT UNIQUE,
    amount_paise BIGINT NOT NULL CHECK (amount_paise >= 0),
    fee_paise BIGINT NOT NULL DEFAULT 0,
    tax_paise BIGINT NOT NULL DEFAULT 0,
    currency TEXT NOT NULL DEFAULT 'INR',
    method TEXT NOT NULL DEFAULT 'upi',
    status TEXT NOT NULL CHECK (status IN ('created', 'authorized', 'captured', 'failed', 'refunded')),
    receipt_number TEXT,
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_payments_tenant ON payments(tenant_id);
CREATE INDEX idx_payments_status ON payments(status);

CREATE TABLE payment_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_event_id TEXT NOT NULL UNIQUE,
    event_type TEXT NOT NULL,
    tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
    payment_id UUID REFERENCES payments(id) ON DELETE SET NULL,
    payload JSONB NOT NULL,
    signature_verified BOOLEAN NOT NULL DEFAULT FALSE,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE refunds (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
    razorpay_refund_id TEXT UNIQUE,
    amount_paise BIGINT NOT NULL CHECK (amount_paise > 0),
    reason TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('pending', 'processed', 'failed')),
    refunded_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_refunds_tenant ON refunds(tenant_id);

-- 10. Connected Social Accounts
CREATE TABLE youtube_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    channel_id TEXT NOT NULL,
    channel_title TEXT NOT NULL,
    channel_thumbnail_url TEXT NOT NULL DEFAULT '',
    access_token_encrypted TEXT NOT NULL,
    refresh_token_encrypted TEXT NOT NULL,
    token_expires_at TIMESTAMPTZ NOT NULL,
    scopes TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'connected' CHECK (status IN ('connected', 'expired', 'revoked', 'disconnected')),
    daily_quota_used INT NOT NULL DEFAULT 0,
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, channel_id)
);
CREATE INDEX idx_youtube_accounts_tenant ON youtube_accounts(tenant_id);

CREATE TABLE instagram_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    ig_user_id TEXT NOT NULL,
    username TEXT NOT NULL,
    account_type TEXT NOT NULL CHECK (account_type IN ('BUSINESS', 'CREATOR', 'MEDIA_CREATOR')),
    profile_picture_url TEXT NOT NULL DEFAULT '',
    access_token_encrypted TEXT NOT NULL,
    token_expires_at TIMESTAMPTZ NOT NULL,
    scopes TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'connected' CHECK (status IN ('connected', 'expired', 'revoked', 'disconnected')),
    daily_publish_count INT NOT NULL DEFAULT 0,
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, ig_user_id)
);
CREATE INDEX idx_instagram_accounts_tenant ON instagram_accounts(tenant_id);

-- 11. Publishing Preferences
CREATE TABLE publishing_preferences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE CASCADE,
    timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    default_publish_time TEXT NOT NULL DEFAULT '18:00',
    same_date_interval_minutes INT NOT NULL DEFAULT 3 CHECK (same_date_interval_minutes >= 2),
    reconciliation_interval_seconds INT NOT NULL DEFAULT 60 CHECK (reconciliation_interval_seconds >= 15),
    auto_publish_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    automation_consent_accepted_at TIMESTAMPTZ,
    content_ownership_confirmed BOOLEAN NOT NULL DEFAULT FALSE,
    default_made_for_kids BOOLEAN NOT NULL DEFAULT FALSE,
    default_synthetic_content BOOLEAN NOT NULL DEFAULT FALSE,
    missed_instagram_policy TEXT NOT NULL DEFAULT 'require_review' CHECK (missed_instagram_policy IN ('require_review', 'skip', 'reschedule_next_slot')),
    retain_transcripts_hours INT NOT NULL DEFAULT 24,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 12. Video Assets & Fingerprints
CREATE TABLE video_assets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
    original_filename TEXT NOT NULL,
    current_filename TEXT NOT NULL,
    local_folder_path TEXT NOT NULL DEFAULT '',
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    duration_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    resolution TEXT NOT NULL DEFAULT '',
    aspect_ratio TEXT NOT NULL DEFAULT '',
    fps DOUBLE PRECISION NOT NULL DEFAULT 0,
    sha256_hash TEXT NOT NULL,
    language TEXT NOT NULL DEFAULT '',
    thumbnail_data_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, sha256_hash)
);
CREATE INDEX idx_video_assets_tenant ON video_assets(tenant_id);
CREATE INDEX idx_video_assets_hash ON video_assets(tenant_id, sha256_hash);

CREATE TABLE video_fingerprints (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_asset_id UUID NOT NULL REFERENCES video_assets(id) ON DELETE CASCADE,
    sha256_hash TEXT NOT NULL,
    perceptual_hashes JSONB NOT NULL DEFAULT '[]'::jsonb,
    audio_fingerprint TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_video_fingerprints_tenant ON video_fingerprints(tenant_id);
CREATE INDEX idx_video_fingerprints_asset ON video_fingerprints(video_asset_id);

-- 13. Video Jobs, Publishing Jobs, Attempts, Publication Records, State Transitions
CREATE TABLE video_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    device_id UUID REFERENCES devices(id) ON DELETE SET NULL,
    video_asset_id UUID NOT NULL REFERENCES video_assets(id) ON DELETE CASCADE,
    state TEXT NOT NULL,
    scheduled_date_utc TIMESTAMPTZ,
    scheduled_publish_at TIMESTAMPTZ,
    generated_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    compliance_decision TEXT NOT NULL DEFAULT 'PENDING' CHECK (compliance_decision IN ('PENDING', 'GREEN', 'YELLOW', 'RED')),
    compliance_reasons JSONB NOT NULL DEFAULT '[]'::jsonb,
    failure_reason TEXT NOT NULL DEFAULT '',
    retry_count INT NOT NULL DEFAULT 0,
    credit_reserved BOOLEAN NOT NULL DEFAULT FALSE,
    credit_consumed BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_video_jobs_tenant_state ON video_jobs(tenant_id, state);
CREATE INDEX idx_video_jobs_scheduled ON video_jobs(tenant_id, scheduled_publish_at);

CREATE TABLE publishing_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID NOT NULL REFERENCES video_jobs(id) ON DELETE CASCADE,
    platform TEXT NOT NULL CHECK (platform IN ('youtube', 'instagram')),
    destination_account_id UUID NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    state TEXT NOT NULL,
    scheduled_publish_at TIMESTAMPTZ NOT NULL,
    upload_progress_pct INT NOT NULL DEFAULT 0,
    upload_speed_bps BIGINT NOT NULL DEFAULT 0,
    eta_seconds INT NOT NULL DEFAULT 0,
    platform_media_id TEXT NOT NULL DEFAULT '',
    platform_publish_url TEXT NOT NULL DEFAULT '',
    failure_reason TEXT NOT NULL DEFAULT '',
    retry_count INT NOT NULL DEFAULT 0,
    worker_lock_id TEXT,
    locked_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (video_job_id, platform, destination_account_id)
);
CREATE INDEX idx_publishing_jobs_tenant ON publishing_jobs(tenant_id);
CREATE INDEX idx_publishing_jobs_state ON publishing_jobs(state, scheduled_publish_at);

CREATE TABLE publishing_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    publishing_job_id UUID NOT NULL REFERENCES publishing_jobs(id) ON DELETE CASCADE,
    attempt_number INT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('started', 'succeeded', 'failed', 'ambiguous')),
    http_status INT,
    error_code TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX idx_publishing_attempts_job ON publishing_attempts(publishing_job_id);

-- Layer 5 Duplicate Prevention: Authoritative per-tenant, per-platform, per-destination-account, per-hash
CREATE TABLE publication_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    platform TEXT NOT NULL CHECK (platform IN ('youtube', 'instagram')),
    destination_account_id UUID NOT NULL,
    sha256_hash TEXT NOT NULL,
    platform_media_id TEXT NOT NULL,
    platform_publish_url TEXT NOT NULL DEFAULT '',
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, platform, destination_account_id, sha256_hash)
);
CREATE INDEX idx_publication_records_lookup ON publication_records(tenant_id, platform, destination_account_id, sha256_hash);

CREATE TABLE job_state_transitions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID REFERENCES video_jobs(id) ON DELETE CASCADE,
    publishing_job_id UUID REFERENCES publishing_jobs(id) ON DELETE CASCADE,
    from_state TEXT NOT NULL,
    to_state TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    actor_type TEXT NOT NULL DEFAULT 'system',
    actor_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_job_transitions_video ON job_state_transitions(video_job_id);

-- 14. AI Requests, API Usage, API Costs & Provider Pricing
CREATE TABLE provider_pricing (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider TEXT NOT NULL,
    model_name TEXT NOT NULL UNIQUE,
    input_cost_per_1m_tokens_usd DOUBLE PRECISION NOT NULL,
    cached_input_cost_per_1m_tokens_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    output_cost_per_1m_tokens_usd DOUBLE PRECISION NOT NULL,
    image_cost_per_unit_usd DOUBLE PRECISION NOT NULL DEFAULT 0,
    usd_to_inr_rate DOUBLE PRECISION NOT NULL DEFAULT 85.0,
    effective_from TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE ai_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID REFERENCES video_jobs(id) ON DELETE SET NULL,
    provider TEXT NOT NULL DEFAULT 'openai',
    model_name TEXT NOT NULL,
    provider_request_id TEXT NOT NULL DEFAULT '',
    input_tokens INT NOT NULL DEFAULT 0,
    cached_input_tokens INT NOT NULL DEFAULT 0,
    output_tokens INT NOT NULL DEFAULT 0,
    image_units INT NOT NULL DEFAULT 0,
    estimated_cost_paise BIGINT NOT NULL DEFAULT 0,
    reconciled_cost_paise BIGINT,
    is_reconciled BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT 'succeeded',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_ai_requests_tenant ON ai_requests(tenant_id);
CREATE INDEX idx_ai_requests_created ON ai_requests(created_at);

CREATE TABLE api_usage (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    operation TEXT NOT NULL,
    units_consumed INT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_api_usage_tenant ON api_usage(tenant_id);

CREATE TABLE api_costs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
    provider TEXT NOT NULL,
    period_date DATE NOT NULL,
    estimated_cost_paise BIGINT NOT NULL DEFAULT 0,
    reconciled_cost_paise BIGINT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, provider, period_date)
);

-- 15. Usage Credits & Usage Ledger
CREATE TABLE usage_credits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE CASCADE,
    total_allocated INT NOT NULL DEFAULT 0,
    reserved INT NOT NULL DEFAULT 0,
    consumed INT NOT NULL DEFAULT 0,
    period_start TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    period_end TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '30 days'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE usage_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID REFERENCES video_jobs(id) ON DELETE SET NULL,
    delta INT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('allocate', 'reserve', 'consume', 'release', 'refund', 'admin_adjust')),
    reason TEXT NOT NULL DEFAULT '',
    actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_usage_ledger_tenant ON usage_ledger(tenant_id);

-- 16. Rate Limit Records
CREATE TABLE rate_limit_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    scope_type TEXT NOT NULL CHECK (scope_type IN ('tenant', 'account', 'platform', 'api_project', 'global')),
    scope_key TEXT NOT NULL,
    window_start TIMESTAMPTZ NOT NULL,
    window_seconds INT NOT NULL,
    request_count INT NOT NULL DEFAULT 0,
    blocked_until TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (scope_type, scope_key, window_start)
);

-- 17. Compliance Checks & Events
CREATE TABLE compliance_checks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID NOT NULL REFERENCES video_jobs(id) ON DELETE CASCADE,
    decision TEXT NOT NULL CHECK (decision IN ('GREEN', 'YELLOW', 'RED')),
    moderation_flagged BOOLEAN NOT NULL DEFAULT FALSE,
    duplicate_risk BOOLEAN NOT NULL DEFAULT FALSE,
    metadata_relevance_ok BOOLEAN NOT NULL DEFAULT TRUE,
    flags JSONB NOT NULL DEFAULT '[]'::jsonb,
    explanation TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_compliance_checks_tenant ON compliance_checks(tenant_id);

CREATE TABLE compliance_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    video_job_id UUID REFERENCES video_jobs(id) ON DELETE SET NULL,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    event_type TEXT NOT NULL,
    message TEXT NOT NULL,
    resolved BOOLEAN NOT NULL DEFAULT FALSE,
    resolved_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_compliance_events_tenant ON compliance_events(tenant_id);

-- 18. Notifications
CREATE TABLE notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    channel TEXT NOT NULL DEFAULT 'in_app' CHECK (channel IN ('in_app', 'email')),
    severity TEXT NOT NULL DEFAULT 'info' CHECK (severity IN ('info', 'success', 'warning', 'error')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_notifications_tenant ON notifications(tenant_id, created_at DESC);

-- 19. Operating Expenses (Super Admin P&L)
CREATE TABLE operating_expenses (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    category TEXT NOT NULL CHECK (category IN ('hosting', 'storage', 'notifications', 'payment_fees', 'support', 'other')),
    description TEXT NOT NULL,
    amount_paise BIGINT NOT NULL CHECK (amount_paise >= 0),
    expense_date DATE NOT NULL,
    created_by UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_operating_expenses_date ON operating_expenses(expense_date);

-- 20. Application Releases
CREATE TABLE application_releases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version TEXT NOT NULL UNIQUE,
    platform TEXT NOT NULL DEFAULT 'windows-x64',
    filename TEXT NOT NULL,
    size_bytes BIGINT NOT NULL DEFAULT 0,
    sha256_checksum TEXT NOT NULL DEFAULT '',
    code_signed BOOLEAN NOT NULL DEFAULT FALSE,
    download_url TEXT NOT NULL,
    changelog TEXT NOT NULL DEFAULT '',
    is_latest BOOLEAN NOT NULL DEFAULT FALSE,
    released_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 21. Audit Logs & System Settings
CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
    actor_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT NOT NULL DEFAULT '',
    ip_address TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_audit_logs_tenant ON audit_logs(tenant_id, created_at DESC);
CREATE INDEX idx_audit_logs_action ON audit_logs(action);

CREATE TABLE system_settings (
    key TEXT PRIMARY KEY,
    value JSONB NOT NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
