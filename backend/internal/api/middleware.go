package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/config"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/ratelimit"
	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/security"
)

const (
	ctxUserID   = "auth_user_id"
	ctxTenantID = "auth_tenant_id"
	ctxRole     = "auth_role"
	ctxMFA      = "auth_mfa"
)

// SecurityHeadersMiddleware applies baseline HTTP security headers.
func SecurityHeadersMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("X-XSS-Protection", "1; mode=block")
		c.Next()
	}
}

// CORSMiddleware enforces configured allowed origins.
func CORSMiddleware(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[o] = true
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" && (allowed[origin] || len(allowed) == 0) {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Razorpay-Signature, X-Tenant-ID")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// RequestSizeLimitMiddleware bounds request bodies to prevent abuse.
func RequestSizeLimitMiddleware(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}

// AuthMiddleware validates the Bearer JWT and populates user/tenant/role context.
func AuthMiddleware(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		tokenStr := ""
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		} else if qTok := c.Query("token"); qTok != "" && c.Request.URL.Path == "/api/v1/events/stream" {
			// SSE EventSource cannot easily set Authorization headers in browsers
			tokenStr = qTok
		}

		if tokenStr == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization token"})
			return
		}

		claims, err := security.ParseAccessToken(tokenStr, cfg.SessionSecret, cfg.JWTIssuer)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}

		// Reject cross-tenant header spoofing attempts
		if hdrTenant := c.GetHeader("X-Tenant-ID"); hdrTenant != "" && claims.Role != "super_admin" && hdrTenant != claims.TenantID {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "cross-tenant access denied"})
			return
		}

		c.Set(ctxUserID, claims.UserID)
		c.Set(ctxTenantID, claims.TenantID)
		c.Set(ctxRole, claims.Role)
		c.Set(ctxMFA, claims.MFAVerified)
		c.Next()
	}
}

// RequireTenant ensures an authenticated customer has a valid tenant context.
func RequireTenant() gin.HandlerFunc {
	return func(c *gin.Context) {
		tid := c.GetString(ctxTenantID)
		if tid == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "tenant context required"})
			return
		}
		c.Next()
	}
}

// RequireSuperAdmin enforces super_admin role AND verified MFA.
func RequireSuperAdmin(requireMFA bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString(ctxRole) != "super_admin" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "super admin access required"})
			return
		}
		if requireMFA && !c.GetBool(ctxMFA) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "MFA verification required for super admin"})
			return
		}
		c.Next()
	}
}

// RateLimitMiddleware applies per-tenant or per-IP rate limiting.
func RateLimitMiddleware(lim *ratelimit.Limiter, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "ip:" + c.ClientIP()
		if tid := c.GetString(ctxTenantID); tid != "" {
			key = "tenant:" + tid
		}
		ok, retryAfter := lim.Allow(key, limit, window, time.Now().UTC())
		if !ok {
			c.Header("Retry-After", retryAfter.Round(time.Second).String())
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded", "retry_after_seconds": int(retryAfter.Seconds())})
			return
		}
		c.Next()
	}
}
