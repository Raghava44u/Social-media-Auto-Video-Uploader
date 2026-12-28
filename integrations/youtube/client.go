package youtube

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	GoogleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenURL    = "https://oauth2.googleapis.com/token"
	YouTubeUploadURL  = "https://www.googleapis.com/upload/youtube/v3/videos"
	YouTubeChannelsURL = "https://www.googleapis.com/youtube/v3/channels"
	DefaultQuotaPerUpload = 1600
)

// Client implements official YouTube Data API v3 OAuth (with PKCE) and resumable uploads.
type Client struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
	HTTPClient   *http.Client
}

// NewClient creates a YouTube Data API v3 client.
func NewClient(clientID, clientSecret, redirectURI string) *Client {
	return &Client{
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: strings.TrimSpace(clientSecret),
		RedirectURI:  strings.TrimSpace(redirectURI),
		HTTPClient:   &http.Client{Timeout: 60 * time.Second},
	}
}

// IsConfigured reports whether Google OAuth credentials are configured.
func (c *Client) IsConfigured() bool {
	return c.ClientID != "" && !strings.HasPrefix(c.ClientID, "replace_") &&
		c.ClientSecret != "" && !strings.HasPrefix(c.ClientSecret, "replace_")
}

// BuildAuthURL constructs an OAuth 2.0 authorization URL with PKCE S256 challenge.
func (c *Client) BuildAuthURL(state, codeVerifier string) string {
	h := sha256.Sum256([]byte(codeVerifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])

	q := url.Values{}
	q.Set("client_id", c.ClientID)
	q.Set("redirect_uri", c.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "https://www.googleapis.com/auth/youtube.upload https://www.googleapis.com/auth/youtube.readonly")
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return GoogleAuthURL + "?" + q.Encode()
}

// TokenResponse holds exchanged OAuth tokens.
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	TokenType    string `json:"token_type"`
}

// ExchangeCode exchanges an authorization code + PKCE verifier for access and refresh tokens.
func (c *Client) ExchangeCode(ctx context.Context, code, codeVerifier string) (*TokenResponse, error) {
	if !c.IsConfigured() {
		return nil, errors.New("google OAuth credentials are not configured")
	}
	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	form.Set("code", code)
	form.Set("code_verifier", codeVerifier)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", c.RedirectURI)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("youtube token exchange failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var tok TokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// RefreshAccessToken exchanges a refresh token for a fresh access token.
func (c *Client) RefreshAccessToken(ctx context.Context, refreshToken string) (*TokenResponse, error) {
	if !c.IsConfigured() {
		return nil, errors.New("google OAuth credentials are not configured")
	}
	form := url.Values{}
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	form.Set("refresh_token", refreshToken)
	form.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("youtube token refresh failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var tok TokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return nil, err
	}
	return &tok, nil
}

// ResumableUploadInit holds the metadata needed to start a YouTube resumable upload session.
type ResumableUploadInit struct {
	Title                   string
	Description             string
	Tags                    []string
	CategoryID              string
	PublishAtUTC            *time.Time
	MadeForKids             bool
	ContainsSyntheticMedia  bool
	ContentLengthBytes      int64
}

// StartResumableUpload initiates a YouTube Data API v3 resumable upload session and returns the upload Location URI.
// Videos scheduled for future publication are uploaded as privacyStatus="private" with publishAt set.
func (c *Client) StartResumableUpload(ctx context.Context, accessToken string, in ResumableUploadInit) (string, error) {
	statusObj := map[string]interface{}{
		"privacyStatus":           "private",
		"selfDeclaredMadeForKids": in.MadeForKids,
	}
	if in.PublishAtUTC != nil {
		statusObj["publishAt"] = in.PublishAtUTC.UTC().Format(time.RFC3339)
	}
	if in.ContainsSyntheticMedia {
		statusObj["containsSyntheticMedia"] = true
	}

	catID := in.CategoryID
	if catID == "" {
		catID = "22"
	}

	bodyObj := map[string]interface{}{
		"snippet": map[string]interface{}{
			"title":       in.Title,
			"description": in.Description,
			"tags":        in.Tags,
			"categoryId":  catID,
		},
		"status": statusObj,
	}
	raw, err := json.Marshal(bodyObj)
	if err != nil {
		return "", err
	}

	u := YouTubeUploadURL + "?uploadType=resumable&part=snippet,status"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	req.Header.Set("X-Upload-Content-Type", "video/mp4")
	if in.ContentLengthBytes > 0 {
		req.Header.Set("X-Upload-Content-Length", fmt.Sprintf("%d", in.ContentLengthBytes))
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return "", fmt.Errorf("youtube resumable init failed status=%d body=%s", resp.StatusCode, string(errBody))
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", errors.New("youtube resumable init missing Location header")
	}
	return loc, nil
}
