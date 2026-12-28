-- 000002_seed_plans.up.sql
INSERT INTO roles (id, name, description) VALUES
    ('customer', 'Customer', 'Standard SaaS tenant customer'),
    ('super_admin', 'Super Admin', 'Platform-wide administrator with MFA required')
ON CONFLICT (id) DO NOTHING;

INSERT INTO plans (id, code, name, description, is_active, sort_order) VALUES
    ('free_trial', 'free_trial', 'Free Trial', 'Try automated video publishing with 3 unique videos', TRUE, 1),
    ('starter', 'starter', 'Starter', '15 unique videos per month with YouTube & Instagram automation', TRUE, 2),
    ('creator', 'creator', 'Creator', '40 unique videos per month and 2 accounts per platform', TRUE, 3),
    ('pro', 'pro', 'Pro', '100 unique videos per month and 5 accounts per platform', TRUE, 4)
ON CONFLICT (id) DO NOTHING;

INSERT INTO plan_versions (id, plan_id, version, price_paise, currency, billing_interval, unique_video_credits, max_accounts_per_platform, max_video_duration_seconds, max_ai_tokens_per_video, is_current) VALUES
    ('11111111-1111-1111-1111-111111111101', 'free_trial', 1, 0, 'INR', 'trial', 3, 1, 600, 3000, TRUE),
    ('11111111-1111-1111-1111-111111111102', 'starter', 1, 4900, 'INR', 'monthly', 15, 1, 1800, 4000, TRUE),
    ('11111111-1111-1111-1111-111111111103', 'creator', 1, 9900, 'INR', 'monthly', 40, 2, 3600, 5000, TRUE),
    ('11111111-1111-1111-1111-111111111104', 'pro', 1, 19900, 'INR', 'monthly', 100, 5, 7200, 6000, TRUE)
ON CONFLICT (plan_id, version) DO NOTHING;

INSERT INTO provider_pricing (provider, model_name, input_cost_per_1m_tokens_usd, cached_input_cost_per_1m_tokens_usd, output_cost_per_1m_tokens_usd, image_cost_per_unit_usd, usd_to_inr_rate) VALUES
    ('openai', 'gpt-4o-mini', 0.15, 0.075, 0.60, 0.00255, 85.0),
    ('openai', 'gpt-4.1-mini', 0.40, 0.10, 1.60, 0.00255, 85.0)
ON CONFLICT (model_name) DO NOTHING;

INSERT INTO system_settings (key, value) VALUES
    ('kill_switch_global_publishing', '{"enabled": false, "reason": ""}'::jsonb),
    ('kill_switch_youtube', '{"enabled": false, "reason": ""}'::jsonb),
    ('kill_switch_instagram', '{"enabled": false, "reason": ""}'::jsonb),
    ('kill_switch_ai', '{"enabled": false, "reason": ""}'::jsonb),
    ('monthly_profit_target_paise', '{"amount_paise": 1000000}'::jsonb),
    ('global_daily_publishing_limit', '{"limit": 5000}'::jsonb),
    ('global_ai_monthly_budget_paise', '{"amount_paise": 1500000}'::jsonb)
ON CONFLICT (key) DO NOTHING;

INSERT INTO application_releases (version, platform, filename, size_bytes, sha256_checksum, code_signed, download_url, changelog, is_latest) VALUES
    ('1.0.0', 'windows-x64', 'Social-Media-Auto-Video-Uploader-Setup-x64.exe', 0, 'pending-release-build', FALSE, 'https://github.com/Raghava44u/Social-media-Auto-Video-Uploader/releases/latest/download/Social-Media-Auto-Video-Uploader-Setup-x64.exe', 'Initial v1.0.0 release with YouTube, YouTube Shorts, and Instagram Reels automation.', TRUE)
ON CONFLICT (version) DO NOTHING;
