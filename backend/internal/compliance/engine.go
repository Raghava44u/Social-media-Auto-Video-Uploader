package compliance

import (
	"regexp"
	"strings"

	"github.com/raghava44u/social-media-auto-video-uploader/backend/internal/models"
)

const (
	MaxYouTubeTitleLen       = 100
	MaxYouTubeDescriptionLen = 5000
	MaxInstagramCaptionLen   = 2200
	MaxHashtags              = 15
)

var promptInjectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ignore\s+(all\s+)?previous\s+instructions`),
	regexp.MustCompile(`(?i)system\s+prompt`),
	regexp.MustCompile(`(?i)execute\s+(shell|command|cmd|powershell)`),
	regexp.MustCompile(`(?i)override\s+(policy|compliance|safety)`),
}

// CheckInput encapsulates all signals evaluated by the Channel Protection & Compliance Engine.
type CheckInput struct {
	ExactDuplicate         bool
	NearDuplicate          bool
	FormatValid            bool
	ModerationFlagged      bool
	ModerationCategories   []string
	OwnershipConfirmed     bool
	AccountAuthorized      bool
	RateLimitOK            bool
	QuotaOK                bool
	Metadata               models.GeneratedMetadata
	Transcript             string
	PlatformPolicyRejected bool
}

// CheckResult is the deterministic GREEN / YELLOW / RED output.
type CheckResult struct {
	Decision    models.ComplianceDecision `json:"decision"`
	Flags       []string                  `json:"flags"`
	Explanation string                    `json:"explanation"`
}

// SanitizeUntrustedText strips potential prompt-injection directives from video transcripts or OCR text.
func SanitizeUntrustedText(raw string) (cleaned string, detected bool) {
	cleaned = raw
	for _, pat := range promptInjectionPatterns {
		if pat.MatchString(cleaned) {
			detected = true
			cleaned = pat.ReplaceAllString(cleaned, "[REDACTED_UNTRUSTED_DIRECTIVE]")
		}
	}
	return strings.TrimSpace(cleaned), detected
}

// Evaluate runs all Channel Protection rules and returns GREEN, YELLOW, or RED.
func Evaluate(in CheckInput) CheckResult {
	var flags []string

	// RED conditions (hard stop)
	if in.ExactDuplicate {
		flags = append(flags, "exact_duplicate_detected")
		return CheckResult{
			Decision:    models.ComplianceRed,
			Flags:       flags,
			Explanation: "Exact duplicate video content was already uploaded or scheduled for this destination account.",
		}
	}
	if !in.AccountAuthorized {
		flags = append(flags, "account_authorization_missing_or_revoked")
		return CheckResult{
			Decision:    models.ComplianceRed,
			Flags:       flags,
			Explanation: "Destination social media account authorization is missing, expired, or revoked.",
		}
	}
	if !in.FormatValid {
		flags = append(flags, "invalid_video_format")
		return CheckResult{
			Decision:    models.ComplianceRed,
			Flags:       flags,
			Explanation: "Video container or codec failed FFprobe validation.",
		}
	}
	if in.PlatformPolicyRejected {
		flags = append(flags, "platform_policy_rejection")
		return CheckResult{
			Decision:    models.ComplianceRed,
			Flags:       flags,
			Explanation: "Platform returned a permanent policy rejection. Automatic retries are disabled.",
		}
	}
	if in.ModerationFlagged {
		flags = append(flags, append([]string{"content_moderation_flagged"}, in.ModerationCategories...)...)
		return CheckResult{
			Decision:    models.ComplianceRed,
			Flags:       flags,
			Explanation: "Content moderation flagged potential policy violations.",
		}
	}

	// YELLOW conditions (hold for customer review)
	requiresReview := false
	var yellowReasons []string

	if in.NearDuplicate {
		requiresReview = true
		flags = append(flags, "near_duplicate_similarity")
		yellowReasons = append(yellowReasons, "Perceptual or audio fingerprint resembles a previously uploaded video.")
	}
	if !in.OwnershipConfirmed {
		requiresReview = true
		flags = append(flags, "ownership_confirmation_required")
		yellowReasons = append(yellowReasons, "Customer content ownership confirmation is required before publishing.")
	}
	if in.Metadata.Compliance.RequiresReview {
		requiresReview = true
		flags = append(flags, in.Metadata.Compliance.Flags...)
		yellowReasons = append(yellowReasons, "AI analysis flagged potential compliance or copyright uncertainty for human review.")
	}
	if _, injected := SanitizeUntrustedText(in.Transcript); injected {
		requiresReview = true
		flags = append(flags, "untrusted_prompt_injection_pattern")
		yellowReasons = append(yellowReasons, "Video transcript contained instruction-like text; metadata held for customer review.")
	}
	NormalizeMetadataLimits(&in.Metadata)
	if !ValidateMetadataLimits(in.Metadata) {
		requiresReview = true
		flags = append(flags, "metadata_limits_exceeded")
		yellowReasons = append(yellowReasons, "Generated title, description, caption, or hashtags exceed platform limits.")
	}
	if !in.RateLimitOK || !in.QuotaOK {
		requiresReview = true
		flags = append(flags, "quota_or_rate_limit_constrained")
		yellowReasons = append(yellowReasons, "Platform rate limit or API quota is currently constrained.")
	}

	if requiresReview {
		return CheckResult{
			Decision:    models.ComplianceYellow,
			Flags:       flags,
			Explanation: strings.Join(yellowReasons, " "),
		}
	}

	return CheckResult{
		Decision:    models.ComplianceGreen,
		Flags:       []string{},
		Explanation: "All configured channel protection and compliance checks passed.",
	}
}

// NormalizeMetadataLimits safely trims generated metadata to platform limits so valid YouTube/Instagram channels are not blocked.
func NormalizeMetadataLimits(m *models.GeneratedMetadata) {
	if r := []rune(m.YouTube.Title); len(r) > MaxYouTubeTitleLen {
		m.YouTube.Title = string(r[:MaxYouTubeTitleLen])
	}
	if r := []rune(m.YouTube.Description); len(r) > MaxYouTubeDescriptionLen {
		m.YouTube.Description = string(r[:MaxYouTubeDescriptionLen])
	}
	if r := []rune(m.Instagram.Caption); len(r) > MaxInstagramCaptionLen {
		m.Instagram.Caption = string(r[:MaxInstagramCaptionLen])
	}
	if len(m.YouTube.Hashtags) > MaxHashtags {
		m.YouTube.Hashtags = m.YouTube.Hashtags[:MaxHashtags]
	}
	if len(m.Instagram.Hashtags) > MaxHashtags {
		m.Instagram.Hashtags = m.Instagram.Hashtags[:MaxHashtags]
	}
}

// ValidateMetadataLimits enforces official YouTube and Instagram length & hashtag limits.
func ValidateMetadataLimits(m models.GeneratedMetadata) bool {
	if len([]rune(m.YouTube.Title)) == 0 || len([]rune(m.YouTube.Title)) > MaxYouTubeTitleLen {
		return false
	}
	if len([]rune(m.YouTube.Description)) > MaxYouTubeDescriptionLen {
		return false
	}
	if len([]rune(m.Instagram.Caption)) > MaxInstagramCaptionLen {
		return false
	}
	if len(m.YouTube.Hashtags) > MaxHashtags || len(m.Instagram.Hashtags) > MaxHashtags {
		return false
	}
	return true
}
