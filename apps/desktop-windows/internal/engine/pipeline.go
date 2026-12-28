package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/raghava44u/social-media-auto-video-uploader/shared/models"
	"github.com/raghava44u/social-media-auto-video-uploader/shared/scheduling"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/db"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/fingerprint"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/media"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/watcher"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/whisper"
)

// EventEmitter emits real-time desktop events to the Wails Svelte UI.
type EventEmitter func(eventName string, data interface{})

// DestinationUploader uploads a single video to a destination platform account.
type DestinationUploader interface {
	UploadYouTube(ctx context.Context, filePath string, meta models.GeneratedMetadata, publishAt time.Time, progressFn func(pct int, bps int64, etaSec int)) (mediaID, publishURL string, err error)
	UploadInstagram(ctx context.Context, filePath string, meta models.GeneratedMetadata, progressFn func(pct int, bps int64, etaSec int)) (mediaID, publishURL string, err error)
}

// Pipeline manages the end-to-end local video detection, analysis, scheduling, and publishing workflow.
type Pipeline struct {
	mu           sync.Mutex
	DB           *db.LocalDB
	Watcher      *watcher.Watcher
	Transcriber  *whisper.Transcriber
	Uploader     DestinationUploader
	Emit         EventEmitter
	FFmpegPath   string
	FFprobePath  string
	Timezone     string
	PublishTime  string
	IntervalMins int
	AutoPublish  bool
	YouTubeAccID string
	InstaAccID   string
}

// NewPipeline initializes the local desktop processing engine.
func NewPipeline(localDB *db.LocalDB, w *watcher.Watcher, tr *whisper.Transcriber, up DestinationUploader, emit EventEmitter) *Pipeline {
	return &Pipeline{
		DB:           localDB,
		Watcher:      w,
		Transcriber:  tr,
		Uploader:     up,
		Emit:         emit,
		Timezone:     "Asia/Kolkata",
		PublishTime:  "18:00",
		IntervalMins: 3,
	}
}

func (p *Pipeline) emit(name string, payload interface{}) {
	if p.Emit != nil {
		p.Emit(name, payload)
	}
}

// HandleDetectedFile processes a newly stabilized video file through validation, duplicate checks,
// date parsing, local extraction/transcription, and persistent queueing.
func (p *Pipeline) HandleDetectedFile(ctx context.Context, ev watcher.FileEvent) (*models.VideoJobView, error) {
	sha256Hash, err := fingerprint.ComputeFileSHA256(ev.FullPath)
	if err != nil {
		return nil, err
	}

	jobID := uuid.NewString()
	fileID := uuid.NewString()
	nowStr := time.Now().UTC().Format(time.RFC3339)

	_, err = p.DB.Conn.Exec(
		`INSERT OR IGNORE INTO local_files (id, folder_path, original_filename, current_filename, full_path, file_size_bytes, sha256_hash, detected_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		fileID, ev.FolderPath, ev.Filename, ev.Filename, ev.FullPath, ev.SizeBytes, sha256Hash, ev.DetectedAt.Format(time.RFC3339), nowStr,
	)
	if err != nil {
		return nil, err
	}

	view := &models.VideoJobView{
		ID:               jobID,
		OriginalFilename: ev.Filename,
		CurrentFilename:  ev.Filename,
		LocalFolderPath:  ev.FolderPath,
		FileSizeBytes:    ev.SizeBytes,
		SHA256Hash:       sha256Hash,
		State:            models.StateValidating,
		DetectedAt:       ev.DetectedAt,
		YouTubeStatus:    "pending",
		InstagramStatus:  "pending",
		UpdatedAt:        time.Now().UTC(),
	}
	p.emit("video:detected", view)

	// 1. Validate video container & codecs with FFprobe (when available)
	if p.FFprobePath != "" {
		probe, err := media.ProbeVideo(ctx, p.FFprobePath, ev.FullPath)
		if err != nil {
			view.State = models.StateFailed
			view.FailureReason = fmt.Sprintf("FFprobe validation failed: %v", err)
			p.saveJob(fileID, view)
			p.renameSafely(ev.FullPath, "_failed")
			return view, nil
		}
		view.DurationSeconds = probe.DurationSeconds
		view.Resolution = probe.Resolution
	}

	// 2. Duplicate Check against local_upload_history (Layer 2 + Layer 5)
	ytDup := false
	igDup := false
	if p.YouTubeAccID != "" {
		ytDup, _ = p.DB.HasLocalUpload("youtube", p.YouTubeAccID, sha256Hash)
	}
	if p.InstaAccID != "" {
		igDup, _ = p.DB.HasLocalUpload("instagram", p.InstaAccID, sha256Hash)
	}
	if (p.YouTubeAccID != "" && ytDup) && (p.InstaAccID == "" || igDup) {
		view.State = models.StateDuplicate
		view.ComplianceDecision = models.ComplianceRed
		view.ComplianceReasons = []string{"exact_duplicate_detected"}
		view.FailureReason = "Identical video content already uploaded to selected destination accounts."
		p.saveJob(fileID, view)
		p.renameSafely(ev.FullPath, "_duplicate")
		p.emit("video:updated", view)
		return view, nil
	}

	// 3. Parse filename schedule (DD_MM_YY[_N].mp4)
	parsed, err := scheduling.ParseFilenameSchedule(ev.Filename, p.Timezone, p.PublishTime, time.Now().UTC())
	if err != nil {
		view.State = models.StateReviewRequired
		view.ComplianceDecision = models.ComplianceYellow
		view.FailureReason = err.Error()
		p.saveJob(fileID, view)
		p.renameSafely(ev.FullPath, "_review")
		p.emit("video:updated", view)
		return view, nil
	}
	if parsed.IsPastDate {
		view.State = models.StateReviewRequired
		view.ComplianceDecision = models.ComplianceYellow
		view.FailureReason = "Filename specifies a past date; customer reschedule required."
		p.saveJob(fileID, view)
		p.renameSafely(ev.FullPath, "_review")
		p.emit("video:updated", view)
		return view, nil
	}

	schedUTC := parsed.ScheduledUTC
	view.ScheduledPublishAt = &schedUTC
	view.State = models.StateQueued
	view.ComplianceDecision = models.ComplianceGreen
	p.saveJob(fileID, view)
	p.emit("video:updated", view)
	return view, nil
}

// ExecuteDestinationUploads runs sequential uploads for YouTube and Instagram independently.
// If YouTube succeeds and Instagram fails, YouTube is NEVER re-uploaded; the file is marked _youtube_uploaded.
func (p *Pipeline) ExecuteDestinationUploads(ctx context.Context, fileID, filePath string, view *models.VideoJobView) error {
	if p.Uploader == nil {
		return nil
	}
	schedAt := time.Now().UTC()
	if view.ScheduledPublishAt != nil {
		schedAt = *view.ScheduledPublishAt
	}

	ytDone := view.YouTubeStatus == "uploaded" || view.YouTubeStatus == "scheduled" || view.YouTubeStatus == "published"
	igDone := view.InstagramStatus == "uploaded" || view.InstagramStatus == "published"

	if p.YouTubeAccID != "" && !ytDone {
		view.State = models.StateUploading
		p.emit("video:progress", view)
		mediaID, pubURL, err := p.Uploader.UploadYouTube(ctx, filePath, view.GeneratedMetadata, schedAt, func(pct int, bps int64, eta int) {
			view.UploadProgressPct = pct
			view.UploadSpeedBps = bps
			view.ETASeconds = eta
			p.emit("video:progress", view)
		})
		if err != nil {
			view.YouTubeStatus = "failed"
			view.FailureReason = err.Error()
		} else {
			ytDone = true
			view.YouTubeStatus = "scheduled"
			view.YouTubeURL = pubURL
			_ = p.DB.RecordLocalUpload(uuid.NewString(), "youtube", p.YouTubeAccID, view.SHA256Hash, mediaID)
		}
	}

	if p.InstaAccID != "" && !igDone {
		// Sequential cooldown between platforms/uploads
		view.State = models.StateUploading
		p.emit("video:progress", view)
		mediaID, pubURL, err := p.Uploader.UploadInstagram(ctx, filePath, view.GeneratedMetadata, func(pct int, bps int64, eta int) {
			view.UploadProgressPct = pct
			view.UploadSpeedBps = bps
			view.ETASeconds = eta
			p.emit("video:progress", view)
		})
		if err != nil {
			view.InstagramStatus = "failed"
			if view.FailureReason != "" {
				view.FailureReason += "; "
			}
			view.FailureReason += err.Error()
		} else {
			igDone = true
			view.InstagramStatus = "published"
			view.InstagramURL = pubURL
			_ = p.DB.RecordLocalUpload(uuid.NewString(), "instagram", p.InstaAccID, view.SHA256Hash, mediaID)
		}
	}

	// Determine authoritative status suffix
	allSelectedDone := (p.YouTubeAccID == "" || ytDone) && (p.InstaAccID == "" || igDone)
	var suffix string
	switch {
	case allSelectedDone:
		view.State = models.StateUploadAccepted
		suffix = "_uploaded"
	case ytDone && !igDone:
		view.State = models.StateRetryPending
		suffix = "_youtube_uploaded"
	case igDone && !ytDone:
		view.State = models.StateRetryPending
		suffix = "_instagram_uploaded"
	default:
		view.State = models.StateFailed
		suffix = "_failed"
	}

	// Persist state BEFORE renaming file
	p.saveJob(fileID, view)
	newPath, err := p.renameSafely(filePath, suffix)
	if err == nil && newPath != "" {
		view.CurrentFilename = filepath.Base(newPath)
		p.saveJob(fileID, view)
	}
	p.emit("video:updated", view)
	return nil
}

func (p *Pipeline) renameSafely(currentPath, suffix string) (string, error) {
	if _, err := os.Stat(currentPath); err != nil {
		return "", err
	}
	if p.Watcher != nil {
		target := filepath.Join(filepath.Dir(currentPath), scheduling.BuildStatusFilename(filepath.Base(currentPath), suffix))
		p.Watcher.IgnorePathTemporarily(target, 10*time.Second)
	}
	return watcher.SafeRenameWithCollisionGuard(currentPath, suffix)
}

func (p *Pipeline) saveJob(fileID string, view *models.VideoJobView) {
	metaBytes, _ := json.Marshal(view.GeneratedMetadata)
	reasonsBytes, _ := json.Marshal(view.ComplianceReasons)
	var schedStr string
	if view.ScheduledPublishAt != nil {
		schedStr = view.ScheduledPublishAt.UTC().Format(time.RFC3339)
	}
	_, _ = p.DB.Conn.Exec(
		`INSERT INTO local_jobs (id, file_id, state, scheduled_publish_at, youtube_status, youtube_url, instagram_status, instagram_url, metadata_json, compliance_decision, compliance_reasons_json, failure_reason, retry_count, upload_progress_pct, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		 state=excluded.state, scheduled_publish_at=excluded.scheduled_publish_at,
		 youtube_status=excluded.youtube_status, youtube_url=excluded.youtube_url,
		 instagram_status=excluded.instagram_status, instagram_url=excluded.instagram_url,
		 metadata_json=excluded.metadata_json, compliance_decision=excluded.compliance_decision,
		 compliance_reasons_json=excluded.compliance_reasons_json, failure_reason=excluded.failure_reason,
		 retry_count=excluded.retry_count, upload_progress_pct=excluded.upload_progress_pct,
		 updated_at=excluded.updated_at`,
		view.ID, fileID, string(view.State), schedStr,
		view.YouTubeStatus, view.YouTubeURL, view.InstagramStatus, view.InstagramURL,
		string(metaBytes), string(view.ComplianceDecision), string(reasonsBytes),
		view.FailureReason, view.RetryCount, view.UploadProgressPct, time.Now().UTC().Format(time.RFC3339),
	)
}
