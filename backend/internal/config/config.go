package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Config holds centralized backend configuration loaded from environment variables.
type Config struct {
	AppEnv                   string
	AppBaseURL               string
	APIPort                  string
	DatabaseURL              string
	SessionSecret            string
	TokenEncryptionKey       string
	JWTIssuer                string
	CORSAllowedOrigins       []string
	OpenAIAPIKey             string
	OpenAIModel              string
	OpenAIModerationModel    string
	OpenAIMonthlyBudgetPaise int64
	GoogleClientID           string
	GoogleClientSecret       string
	GoogleRedirectURI        string
	MetaAppID                string
	MetaAppSecret            string
	MetaRedirectURI          string
	RazorpayMode             string
	PaymentsEnabled          bool
	AllowGuestMode           bool
	RazorpayKeyID            string
	RazorpayKeySecret        string
	RazorpayWebhookSecret    string
	SMTPHost                 string
	SMTPPort                 int
	SMTPUsername             string
	SMTPPassword             string
	SMTPFromEmail            string
	SuperAdminEmail          string
	SuperAdminBootstrapToken string
}

// Load reads configuration from .env (if present) and environment variables with safe development defaults.
func Load() *Config {
	loadDotEnv(".env")
	loadDotEnv("../.env")
	originsRaw := getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:5174,http://localhost:5175")
	var origins []string
	for _, o := range strings.Split(originsRaw, ",") {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}

	appEnv := getEnv("APP_ENV", "development")
	allowGuestDefault := "false"
	if appEnv == "development" {
		allowGuestDefault = "true"
	}

	return &Config{
		AppEnv:                   appEnv,
		AppBaseURL:               getEnv("APP_BASE_URL", "http://localhost:8080"),
		APIPort:                  getEnv("API_PORT", "8080"),
		DatabaseURL:              getEnv("DATABASE_URL", ""),
		SessionSecret:            getEnv("SESSION_SECRET", "dev-only-session-secret-change-in-production-32bytes"),
		TokenEncryptionKey:       getEnv("TOKEN_ENCRYPTION_KEY", "dev-only-32-byte-aes-gcm-key-123"),
		JWTIssuer:                getEnv("JWT_ISSUER", "social-media-auto-video-uploader"),
		CORSAllowedOrigins:       origins,
		OpenAIAPIKey:             getEnv("OPENAI_API_KEY", ""),
		OpenAIModel:              getEnv("OPENAI_MODEL", "gpt-4o-mini"),
		OpenAIModerationModel:    getEnv("OPENAI_MODERATION_MODEL", "omni-moderation-latest"),
		OpenAIMonthlyBudgetPaise: getEnvInt64("OPENAI_MONTHLY_BUDGET", 1500000),
		GoogleClientID:           getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:       getEnv("GOOGLE_CLIENT_SECRET", ""),
		GoogleRedirectURI:        getEnv("GOOGLE_REDIRECT_URI", "http://localhost:8080/api/v1/oauth/youtube/callback"),
		MetaAppID:                getEnv("META_APP_ID", ""),
		MetaAppSecret:            getEnv("META_APP_SECRET", ""),
		MetaRedirectURI:          getEnv("META_REDIRECT_URI", "http://localhost:8080/api/v1/oauth/instagram/callback"),
		RazorpayMode:             getEnv("RAZORPAY_MODE", "test"),
		PaymentsEnabled:          getEnv("PAYMENTS_ENABLED", "false") == "true",
		AllowGuestMode:           getEnv("ALLOW_GUEST_MODE", allowGuestDefault) == "true",
		RazorpayKeyID:            getEnv("RAZORPAY_KEY_ID", ""),
		RazorpayKeySecret:        getEnv("RAZORPAY_KEY_SECRET", ""),
		RazorpayWebhookSecret:    getEnv("RAZORPAY_WEBHOOK_SECRET", ""),
		SMTPHost:                 getEnv("SMTP_HOST", ""),
		SMTPPort:                 getEnvInt("SMTP_PORT", 587),
		SMTPUsername:             getEnv("SMTP_USERNAME", ""),
		SMTPPassword:             getEnv("SMTP_PASSWORD", ""),
		SMTPFromEmail:            getEnv("SMTP_FROM_EMAIL", "noreply@example.com"),
		SuperAdminEmail:          getEnv("SUPER_ADMIN_EMAIL", ""),
		SuperAdminBootstrapToken: getEnv("SUPER_ADMIN_BOOTSTRAP_TOKEN", ""),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
	}
	return fallback
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
