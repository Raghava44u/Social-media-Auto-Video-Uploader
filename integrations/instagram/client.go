package instagram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	MetaAuthURL  = "https://www.instagram.com/oauth/authorize"
	MetaTokenURL = "https://api.instagram.com/oauth/access_token"
	GraphBaseURL = "https://graph.instagram.com/v21.0"
)

// Client implements the official Meta Instagram Graph API for Business & Creator Reels publishing.
type Client struct {
	AppID       string
	AppSecret   string
	RedirectURI string
	HTTPClient  *http.Client
}

// NewClient creates an Instagram Graph API client.
func NewClient(appID, appSecret, redirectURI string) *Client {
	return &Client{
		AppID:       strings.TrimSpace(appID),
		AppSecret:   strings.TrimSpace(appSecret),
		RedirectURI: strings.TrimSpace(redirectURI),
		HTTPClient:  &http.Client{Timeout: 45 * time.Second},
	}
}

// IsConfigured reports whether Meta App credentials are configured.
func (c *Client) IsConfigured() bool {
	return c.AppID != "" && !strings.HasPrefix(c.AppID, "replace_") &&
		c.AppSecret != "" && !strings.HasPrefix(c.AppSecret, "replace_")
}

// BuildAuthURL constructs the Meta Instagram OAuth URL with required publishing scopes.
func (c *Client) BuildAuthURL(state string) string {
	q := url.Values{}
	q.Set("client_id", c.AppID)
	q.Set("redirect_uri", c.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "instagram_business_basic,instagram_business_content_publish")
	q.Set("state", state)
	return MetaAuthURL + "?" + q.Encode()
}

// AccountProfile represents an authenticated Instagram Business/Creator profile.
type AccountProfile struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	AccountType string `json:"account_type"`
}

// ValidateProfessionalAccount checks that the Instagram account is BUSINESS or CREATOR/MEDIA_CREATOR.
func ValidateProfessionalAccount(accountType string) error {
	switch strings.ToUpper(strings.TrimSpace(accountType)) {
	case "BUSINESS", "CREATOR", "MEDIA_CREATOR":
		return nil
	default:
		return fmt.Errorf("personal Instagram accounts (%q) are not supported for official API publishing; please switch to a Business or Creator account", accountType)
	}
}

// CreateReelContainer creates an Instagram Reels media container via the official Graph API.
func (c *Client) CreateReelContainer(ctx context.Context, igUserID, accessToken, caption, videoURL string, shareToFeed bool) (string, error) {
	if !c.IsConfigured() {
		return "", errors.New("meta Instagram credentials are not configured")
	}
	form := url.Values{}
	form.Set("media_type", "REELS")
	form.Set("caption", caption)
	if videoURL != "" {
		form.Set("video_url", videoURL)
	}
	if shareToFeed {
		form.Set("share_to_feed", "true")
	}
	form.Set("access_token", accessToken)

	endpoint := fmt.Sprintf("%s/%s/media", GraphBaseURL, url.PathEscape(igUserID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("instagram container creation failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// PublishContainer publishes a FINISHED Instagram Reels media container.
func (c *Client) PublishContainer(ctx context.Context, igUserID, creationID, accessToken string) (string, error) {
	if !c.IsConfigured() {
		return "", errors.New("meta Instagram credentials are not configured")
	}
	form := url.Values{}
	form.Set("creation_id", creationID)
	form.Set("access_token", accessToken)

	endpoint := fmt.Sprintf("%s/%s/media_publish", GraphBaseURL, url.PathEscape(igUserID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("instagram publish failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}
