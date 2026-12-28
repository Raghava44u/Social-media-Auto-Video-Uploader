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
	"os"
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

// ChannelInfo holds basic metadata for the authenticated user's YouTube channel.
type ChannelInfo struct {
	ID    string
	Title string
}

// GetMyChannel fetches the authenticated user's YouTube channel ID and title.
func (c *Client) GetMyChannel(ctx context.Context, accessToken string) (*ChannelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, YouTubeChannelsURL+"?part=snippet&mine=true", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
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
		return nil, fmt.Errorf("youtube channels lookup failed status=%d body=%s", resp.StatusCode, string(body))
	}
	var parsed struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title string `json:"title"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Items) == 0 {
		return nil, errors.New("no YouTube channel found on this Google account")
	}
	return &ChannelInfo{
		ID:    parsed.Items[0].ID,
		Title: parsed.Items[0].Snippet.Title,
	}, nil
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

// UploadedVideo holds the result of a completed YouTube resumable upload.
type UploadedVideo struct {
	VideoID string
	URL     string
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

// UploadVideoFile uploads a local video file to YouTube using the resumable upload protocol.
// If publishAtUTC is non-nil and in the future, YouTube schedules the video as private until publishAtUTC.
// Otherwise privacyStatus (private | unlisted | public) is applied directly.
func (c *Client) UploadVideoFile(ctx context.Context, accessToken, filePath string, in ResumableUploadInit, privacyStatus string) (*UploadedVideo, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	in.ContentLengthBytes = st.Size()

	if privacyStatus == "" {
		privacyStatus = "private"
	}
	statusObj := map[string]interface{}{
		"privacyStatus":           privacyStatus,
		"selfDeclaredMadeForKids": in.MadeForKids,
	}
	if in.PublishAtUTC != nil && in.PublishAtUTC.After(time.Now().UTC().Add(2*time.Minute)) {
		statusObj["privacyStatus"] = "private"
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
		return nil, err
	}

	initURL := YouTubeUploadURL + "?uploadType=resumable&part=snippet,status"
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, initURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	initReq.Header.Set("Authorization", "Bearer "+accessToken)
	initReq.Header.Set("Content-Type", "application/json; charset=UTF-8")
	initReq.Header.Set("X-Upload-Content-Type", "video/mp4")
	initReq.Header.Set("X-Upload-Content-Length", fmt.Sprintf("%d", st.Size()))

	initResp, err := c.HTTPClient.Do(initReq)
	if err != nil {
		return nil, err
	}
	defer initResp.Body.Close()
	if initResp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(initResp.Body, 1<<20))
		return nil, fmt.Errorf("youtube upload init failed status=%d body=%s", initResp.StatusCode, string(errBody))
	}
	uploadLoc := initResp.Header.Get("Location")
	if uploadLoc == "" {
		return nil, errors.New("youtube upload init missing Location header")
	}

	// Upload bytes with no short client timeout for larger video files.
	uploadClient := &http.Client{Timeout: 30 * time.Minute}
	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadLoc, f)
	if err != nil {
		return nil, err
	}
	putReq.ContentLength = st.Size()
	putReq.Header.Set("Content-Type", "video/mp4")
	putResp, err := uploadClient.Do(putReq)
	if err != nil {
		return nil, err
	}
	defer putResp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(putResp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if putResp.StatusCode >= 400 {
		return nil, fmt.Errorf("youtube upload failed status=%d body=%s", putResp.StatusCode, string(respBody))
	}
	var res struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(respBody, &res); err != nil {
		return nil, err
	}
	if res.ID == "" {
		return nil, errors.New("youtube upload response missing video id")
	}
	return &UploadedVideo{
		VideoID: res.ID,
		URL:     "https://www.youtube.com/watch?v=" + res.ID,
	}, nil
}
