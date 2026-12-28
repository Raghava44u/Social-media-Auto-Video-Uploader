-- 000002_seed_plans.down.sql
DELETE FROM application_releases WHERE version = '1.0.0';
DELETE FROM system_settings WHERE key IN (
    'kill_switch_global_publishing',
    'kill_switch_youtube',
    'kill_switch_instagram',
    'kill_switch_ai',
    'monthly_profit_target_paise',
    'global_daily_publishing_limit',
    'global_ai_monthly_budget_paise'
);
DELETE FROM provider_pricing WHERE model_name IN ('gpt-4o-mini', 'gpt-4.1-mini');
DELETE FROM plan_versions WHERE plan_id IN ('free_trial', 'starter', 'creator', 'pro');
DELETE FROM plans WHERE id IN ('free_trial', 'starter', 'creator', 'pro');
DELETE FROM roles WHERE id IN ('customer', 'super_admin');
