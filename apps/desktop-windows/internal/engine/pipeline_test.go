package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/raghava44u/social-media-auto-video-uploader/shared/models"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/db"
	"github.com/raghava44u/social-media-auto-video-uploader/desktop/internal/watcher"
)

type mockUploader struct {
	ytCalls int
	igCalls int
	failIG  bool
}

func (m *mockUploader) UploadYouTube(ctx context.Context, filePath string, meta models.GeneratedMetadata, publishAt time.Time, progressFn func(int, int64, int)) (string, string, error) {
	m.ytCalls++
	return "yt-vid-123", "https://youtube.com/watch?v=yt-vid-123", nil
}

func (m *mockUploader) UploadInstagram(ctx context.Context, filePath string, meta models.GeneratedMetadata, progressFn func(int, int64, int)) (string, string, error) {
	m.igCalls++
	if m.failIG {
		return "", "", errors.New("instagram transient failure")
	}
	return "ig-reel-456", "https://instagram.com/reel/ig-reel-456", nil
}

func TestScenarios_Dedup_PartialSuccess_Rename(t *testing.T) {
	tmp := t.TempDir()
	localDB, err := db.OpenSQLite(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer localDB.Close()

	up := &mockUploader{failIG: true}
	p := NewPipeline(localDB, nil, nil, up, nil)
	p.YouTubeAccID = "yt-acc-1"
	p.InstaAccID = "ig-acc-1"

	// Create 28_12_26.mp4 (or future date 29_12_26.mp4)
	vid1 := filepath.Join(tmp, "29_12_26.mp4")
	if err := os.WriteFile(vid1, []byte("identical-video-bytes-001"), 0644); err != nil {
		t.Fatal(err)
	}

	view1, err := p.HandleDetectedFile(context.Background(), watcher.FileEvent{
		FolderPath: tmp,
		FullPath:   vid1,
		Filename:   "29_12_26.mp4",
		SizeBytes:  25,
		DetectedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Scenario D: Partial success (YouTube succeeds, Instagram fails -> _youtube_uploaded)
	if err := p.ExecuteDestinationUploads(context.Background(), "f1", vid1, view1); err != nil {
		t.Fatal(err)
	}
	if up.ytCalls != 1 || up.igCalls != 1 {
		t.Fatalf("unexpected call counts: yt=%d ig=%d", up.ytCalls, up.igCalls)
	}
	partialPath := filepath.Join(tmp, "29_12_26_youtube_uploaded.mp4")
	if _, err := os.Stat(partialPath); err != nil {
		t.Fatalf("expected %s to exist after partial upload", partialPath)
	}

	// Retry: YouTube must NOT be called again; Instagram succeeds -> _uploaded
	up.failIG = false
	if err := p.ExecuteDestinationUploads(context.Background(), "f1", partialPath, view1); err != nil {
		t.Fatal(err)
	}
	if up.ytCalls != 1 {
		t.Fatalf("YouTube was re-uploaded! ytCalls=%d, want 1", up.ytCalls)
	}
	finalPath := filepath.Join(tmp, "29_12_26_uploaded.mp4")
	if _, err := os.Stat(finalPath); err != nil {
		t.Fatalf("expected %s to exist after full upload", finalPath)
	}

	// Scenario A: Identical video with different filename -> marked _duplicate, never uploaded
	vid2 := filepath.Join(tmp, "30_12_26.mp4")
	if err := os.WriteFile(vid2, []byte("identical-video-bytes-001"), 0644); err != nil {
		t.Fatal(err)
	}
	view2, err := p.HandleDetectedFile(context.Background(), watcher.FileEvent{
		FolderPath: tmp,
		FullPath:   vid2,
		Filename:   "30_12_26.mp4",
		SizeBytes:  25,
		DetectedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if view2.State != models.StateDuplicate {
		t.Fatalf("expected StateDuplicate, got %s", view2.State)
	}
	if _, err := os.Stat(filepath.Join(tmp, "30_12_26_duplicate.mp4")); err != nil {
		t.Fatalf("expected 30_12_26_duplicate.mp4 to exist")
	}
}
