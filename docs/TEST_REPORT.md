# Test Report

Automated tests are implemented across:
- `backend/internal/scheduling/scheduler_test.go` (date parsing, same-date slots, status filenames)
- `backend/internal/compliance/engine_test.go` (GREEN/YELLOW/RED rules, prompt-injection detection)
- `backend/internal/analytics/profit_test.go` (paise profit calculation, ₹10,000 target, tenant cost alerts)
- `backend/internal/api/router_test.go` (registration, cross-tenant 403 isolation, test-mode Razorpay billing, AI analysis, Super Admin financial overview)
- `apps/desktop-windows/internal/engine/pipeline_test.go` (SQLite WAL, Scenario A duplicate protection, Scenario D partial success `_youtube_uploaded` without re-uploading YouTube, `_uploaded` rename)

See final delivery report for exact post-edit execution results.
