package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/config"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/ratelimit"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/realtime"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/store"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/instagram"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/openai"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/razorpay"
	"github.com/raghava44u/social-media-auto-video-uploader/integrations/youtube"
)

func newTestServer(paymentsEnabled bool) http.Handler {
	cfg := config.Load()
	cfg.RazorpayMode = "test"
	cfg.PaymentsEnabled = paymentsEnabled
	cfg.SuperAdminBootstrapToken = "test-bootstrap-secret-123"
	st := store.NewMemoryStore()
	srv := &Server{
		Cfg:       cfg,
		Store:     st,
		Hub:       realtime.NewHub(),
		Limiter:   ratelimit.NewLimiter(),
		OpenAI:    openai.NewClient("", "gpt-4o-mini", "omni-moderation-latest"),
		YouTube:   youtube.NewClient("", "", ""),
		Instagram: instagram.NewClient("", "", ""),
		Razorpay:  razorpay.NewClient("test", "", "", ""),
	}
	return NewRouter(srv)
}

func doJSON(t *testing.T, h http.Handler, method, path, token string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTenantIsolationAndFinancialFlow(t *testing.T) {
	h := newTestServer(true)

	// 1. Register Tenant A and Tenant B
	recA := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "a@example.com", "full_name": "Tenant A", "password": "password123",
	})
	if recA.Code != http.StatusCreated {
		t.Fatalf("register A failed: %d %s", recA.Code, recA.Body.String())
	}
	var regA struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(recA.Body.Bytes(), &regA)

	recB := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "b@example.com", "full_name": "Tenant B", "password": "password123",
	})
	if recB.Code != http.StatusCreated {
		t.Fatalf("register B failed: %d", recB.Code)
	}
	var regB struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(recB.Body.Bytes(), &regB)

	// 2. Tenant A syncs a video job
	syncRec := doJSON(t, h, http.MethodPost, "/api/v1/videos/sync", regA.AccessToken, map[string]interface{}{
		"id":                "job-tenant-a-1",
		"original_filename": "29_12_26.mp4",
		"current_filename":  "29_12_26.mp4",
		"sha256_hash":       "abc123",
		"state":             "QUEUED",
	})
	if syncRec.Code != http.StatusOK {
		t.Fatalf("sync A failed: %d %s", syncRec.Code, syncRec.Body.String())
	}

	// 3. Scenario G: Tenant B attempts to access Tenant A's video job -> MUST BE 403 Forbidden
	crossRec := doJSON(t, h, http.MethodGet, "/api/v1/videos/job-tenant-a-1", regB.AccessToken, nil)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on cross-tenant access, got %d", crossRec.Code)
	}

	// 4. Scenario F: Tenant A verifies a test-mode Razorpay payment & runs AI analysis
	payRec := doJSON(t, h, http.MethodPost, "/api/v1/billing/verify", regA.AccessToken, map[string]interface{}{
		"plan_code":           "starter",
		"razorpay_order_id":   "order_test_1",
		"razorpay_payment_id": "pay_test_1",
		"razorpay_signature":  "sig_test",
		"amount_paise":        4900,
	})
	if payRec.Code != http.StatusOK {
		t.Fatalf("billing verify failed: %d %s", payRec.Code, payRec.Body.String())
	}

	aiRec := doJSON(t, h, http.MethodPost, "/api/v1/ai/analyze", regA.AccessToken, map[string]interface{}{
		"job_id":             "job-tenant-a-1",
		"transcript":         "Quick productivity tips for creators.",
		"duration_seconds":   30,
		"aspect_ratio":       "9:16",
		"ownership_confirmed": true,
	})
	if aiRec.Code != http.StatusOK {
		t.Fatalf("ai analyze failed: %d %s", aiRec.Code, aiRec.Body.String())
	}

	// 5. Bootstrap Super Admin & verify financial overview
	admRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/admin/bootstrap", "", map[string]string{
		"bootstrap_token": "test-bootstrap-secret-123",
		"email":           "admin@example.com",
		"full_name":       "Super Admin",
		"password":        "supersecret1234",
	})
	if admRec.Code != http.StatusCreated {
		t.Fatalf("admin bootstrap failed: %d %s", admRec.Code, admRec.Body.String())
	}
	var adm struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(admRec.Body.Bytes(), &adm)

	ovRec := doJSON(t, h, http.MethodGet, "/api/v1/admin/overview", adm.AccessToken, nil)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("admin overview failed: %d %s", ovRec.Code, ovRec.Body.String())
	}
	var ov struct {
		ProfitSummary struct {
			GrossRevenuePaise int64 `json:"gross_revenue_paise"`
			AIExpensesPaise   int64 `json:"ai_expenses_paise"`
		} `json:"profit_summary"`
	}
	_ = json.Unmarshal(ovRec.Body.Bytes(), &ov)
	if ov.ProfitSummary.GrossRevenuePaise != 4900 {
		t.Fatalf("expected gross revenue 4900 paise, got %d", ov.ProfitSummary.GrossRevenuePaise)
	}
	if ov.ProfitSummary.AIExpensesPaise <= 0 {
		t.Fatalf("expected recorded AI expenses > 0, got %d", ov.ProfitSummary.AIExpensesPaise)
	}
}

func TestPaymentsDisabledByDefault(t *testing.T) {
	h := newTestServer(false)
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "nopay@example.com", "full_name": "No Pay", "password": "password123",
	})
	var reg struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &reg)

	chk := doJSON(t, h, http.MethodPost, "/api/v1/billing/checkout", reg.AccessToken, map[string]string{
		"plan_code": "starter",
	})
	if chk.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when payments disabled, got %d", chk.Code)
	}
}

func TestLocalSessionGuestMode(t *testing.T) {
	// Enabled in development/guest mode: mints a valid token that can hit YouTube OAuth start
	cfg := config.Load()
	cfg.AllowGuestMode = true
	srv := &Server{
		Cfg:       cfg,
		Store:     store.NewMemoryStore(),
		Hub:       realtime.NewHub(),
		Limiter:   ratelimit.NewLimiter(),
		OpenAI:    openai.NewClient("", "gpt-4o-mini", "omni-moderation-latest"),
		YouTube:   youtube.NewClient("", "", ""),
		Instagram: instagram.NewClient("", "", ""),
		Razorpay:  razorpay.NewClient("test", "", "", ""),
	}
	h := NewRouter(srv)

	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/local-session", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("local-session failed: %d %s", rec.Code, rec.Body.String())
	}
	var sess struct {
		AccessToken string `json:"access_token"`
		GuestMode   bool   `json:"guest_mode"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sess)
	if sess.AccessToken == "" || !sess.GuestMode {
		t.Fatalf("expected access_token and guest_mode=true, got %+v", sess)
	}

	ytRec := doJSON(t, h, http.MethodGet, "/api/v1/oauth/youtube/start", sess.AccessToken, nil)
	if ytRec.Code != http.StatusOK {
		t.Fatalf("youtube oauth start failed with local session: %d %s", ytRec.Code, ytRec.Body.String())
	}

	// Disabled guest mode: returns 403 Forbidden
	cfg.AllowGuestMode = false
	denied := doJSON(t, h, http.MethodPost, "/api/v1/auth/local-session", "", nil)
	if denied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when AllowGuestMode=false, got %d", denied.Code)
	}
}
