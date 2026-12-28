package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/raghava44u/social-media-auto-video-uploader/shared/models"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/credentials"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/db"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/engine"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/startup"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/watcher"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/whisper"
)

// App exposes Wails-bound methods to the Svelte desktop frontend.
type App struct {
	ctx         context.Context
	appDataDir  string
	localDB     *db.LocalDB
	watcher     *watcher.Watcher
	pipeline    *engine.Pipeline
	autoStart   bool
	minimized   bool
	openBrowser func(url string)
}

// NewApp initializes the Windows desktop application controller.
func NewApp() (*App, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		cfgDir = "."
	}
	appData := filepath.Join(cfgDir, "SocialMediaAutoVideoUploader")
	if err := os.MkdirAll(appData, 0700); err != nil {
		return nil, err
	}

	localDB, err := db.OpenSQLite(filepath.Join(appData, "local.db"))
	if err != nil {
		return nil, err
	}

	a := &App{
		appDataDir: appData,
		localDB:    localDB,
	}

	w := watcher.New(60*time.Second, func(ev watcher.FileEvent) {
		if a.pipeline != nil && a.ctx != nil {
			_, _ = a.pipeline.HandleDetectedFile(a.ctx, ev)
		}
	})
	tr := whisper.New("", "base")
	p := engine.NewPipeline(localDB, w, tr, nil, nil)

	// Auto-detect bundled ffmpeg.exe / ffprobe.exe next to the executable (falls back to PATH if present)
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		if _, err := os.Stat(filepath.Join(exeDir, "ffmpeg.exe")); err == nil {
			p.FFmpegPath = filepath.Join(exeDir, "ffmpeg.exe")
		}
		if _, err := os.Stat(filepath.Join(exeDir, "ffprobe.exe")); err == nil {
			p.FFprobePath = filepath.Join(exeDir, "ffprobe.exe")
		}
	}

	a.watcher = w
	a.pipeline = p
	return a, nil
}

func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	// Reload previously configured monitored folder(s) from SQLite on startup
	if savedFolder, err := a.localDB.GetSetting("monitored_folder_primary"); err == nil && savedFolder != "" {
		_ = a.watcher.AddFolder(savedFolder)
	}
	go func() {
		_ = a.watcher.Start(ctx)
	}()
}

func (a *App) Shutdown() {
	if a.localDB != nil {
		_ = a.localDB.Close()
	}
}

// AddMonitoredFolder registers a local folder for automatic monitoring.
func (a *App) AddMonitoredFolder(folderPath string) error {
	if err := a.watcher.AddFolder(folderPath); err != nil {
		return err
	}
	return a.localDB.SetSetting("monitored_folder_primary", folderPath)
}

// SetWindowsAutoStart enables or disables launching with Windows.
func (a *App) SetWindowsAutoStart(enabled bool) error {
	exe, _ := os.Executable()
	a.autoStart = enabled
	_ = a.localDB.SetSetting("windows_autostart", map[bool]string{true: "true", false: "false"}[enabled])
	return startup.SetAutoStart(enabled, exe)
}

// SaveAuthToken stores the backend session token using Windows DPAPI.
func (a *App) SaveAuthToken(token string) error {
	return credentials.SaveSecret(a.appDataDir, "session_token", token)
}

// GetSavedState returns persisted backend URL, auth status, and monitored folder for the desktop UI.
func (a *App) GetSavedState() map[string]interface{} {
	backendURL, _ := a.localDB.GetSetting("backend_url")
	if backendURL == "" {
		backendURL = "http://localhost:8080"
	}
	folder, _ := a.localDB.GetSetting("monitored_folder_primary")
	tok, _ := credentials.LoadSecret(a.appDataDir, "session_token")
	return map[string]interface{}{
		"backend_url":      backendURL,
		"signed_in":        tok != "",
		"monitored_folder": folder,
	}
}

// SignIn authenticates with the centralized Go backend and stores the JWT via Windows DPAPI.
func (a *App) SignIn(backendURL, email, password string) (string, error) {
	return a.authRequest(backendURL, "/api/v1/auth/login", map[string]string{
		"email": email, "password": password,
	})
}

// RegisterAccount registers a new customer on the centralized Go backend and stores the JWT via DPAPI.
func (a *App) RegisterAccount(backendURL, fullName, email, password string) (string, error) {
	return a.authRequest(backendURL, "/api/v1/auth/register", map[string]string{
		"full_name": fullName, "email": email, "password": password,
	})
}

func (a *App) authRequest(backendURL, path string, payload map[string]string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(backendURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	_ = a.localDB.SetSetting("backend_url", base)

	raw, _ := json.Marshal(payload)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Post(base+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("cannot reach backend at %s: %w", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]interface{}
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode >= 400 {
		if msg, ok := parsed["error"].(string); ok {
			return "", fmt.Errorf("%s", msg)
		}
		return "", fmt.Errorf("authentication failed (status %d)", resp.StatusCode)
	}
	tok, _ := parsed["access_token"].(string)
	if tok == "" {
		return "", fmt.Errorf("missing access_token in response")
	}
	if err := a.SaveAuthToken(tok); err != nil {
		return "", err
	}
	return tok, nil
}

// ConnectPlatformOAuth fetches the official OAuth URL with requested permissions and opens the browser.
// If no account session exists yet, it automatically attempts to start a local guest session so users
// can sync YouTube right away without creating an account first.
func (a *App) ConnectPlatformOAuth(platform string) (map[string]interface{}, error) {
	base, _ := a.localDB.GetSetting("backend_url")
	if base == "" {
		base = "http://localhost:8080"
	}
	base = strings.TrimRight(base, "/")

	tok, _ := credentials.LoadSecret(a.appDataDir, "session_token")
	if tok == "" {
		var err error
		tok, err = a.authRequest(base, "/api/v1/auth/local-session", map[string]string{})
		if err != nil {
			return nil, fmt.Errorf("please sign in first or enable local guest mode on backend before connecting %s: %w", platform, err)
		}
	}
	req, err := http.NewRequest(http.MethodGet, base+"/api/v1/oauth/"+platform+"/start", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("cannot reach backend at %s: %w", base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]interface{}
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%v", parsed["error"])
	}
	if configured, _ := parsed["configured"].(bool); configured {
		if authURL, _ := parsed["auth_url"].(string); authURL != "" && a.openBrowser != nil {
			a.openBrowser(authURL)
		}
	}
	return parsed, nil
}

// ListLocalJobs returns all persisted local video jobs for the real-time dashboard.
func (a *App) ListLocalJobs() ([]models.VideoJobView, error) {
	rows, err := a.localDB.Conn.Query(`
		SELECT j.id, f.original_filename, f.current_filename, f.folder_path, f.file_size_bytes,
		       f.duration_seconds, f.resolution, f.sha256_hash, j.state, COALESCE(j.scheduled_publish_at,''),
		       j.youtube_status, j.youtube_url, j.instagram_status, j.instagram_url,
		       j.metadata_json, j.compliance_decision, j.failure_reason, j.retry_count, j.upload_progress_pct, f.detected_at, j.updated_at
		FROM local_jobs j
		JOIN local_files f ON f.id = j.file_id
		ORDER BY f.detected_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.VideoJobView
	for rows.Next() {
		var v models.VideoJobView
		var stateStr, schedStr, metaJSON, compStr, detStr, updStr string
		if err := rows.Scan(
			&v.ID, &v.OriginalFilename, &v.CurrentFilename, &v.LocalFolderPath, &v.FileSizeBytes,
			&v.DurationSeconds, &v.Resolution, &v.SHA256Hash, &stateStr, &schedStr,
			&v.YouTubeStatus, &v.YouTubeURL, &v.InstagramStatus, &v.InstagramURL,
			&metaJSON, &compStr, &v.FailureReason, &v.RetryCount, &v.UploadProgressPct, &detStr, &updStr,
		); err != nil {
			continue
		}
		v.State = models.JobState(stateStr)
		v.ComplianceDecision = models.ComplianceDecision(compStr)
		_ = json.Unmarshal([]byte(metaJSON), &v.GeneratedMetadata)
		if t, err := time.Parse(time.RFC3339, schedStr); err == nil {
			v.ScheduledPublishAt = &t
		}
		v.DetectedAt, _ = time.Parse(time.RFC3339, detStr)
		v.UpdatedAt, _ = time.Parse(time.RFC3339, updStr)
		out = append(out, v)
	}
	return out, nil
}
