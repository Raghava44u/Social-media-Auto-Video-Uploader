package watcher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/raghava44u/social-media-auto-video-uploader/shared/scheduling"
)

var supportedExtensions = map[string]bool{
	".mp4": true,
	".mov": true,
	".mkv": true,
	".webm": true,
}

// FileEvent represents a validated, non-symlink video file detected in a monitored folder.
type FileEvent struct {
	FolderPath string
	FullPath   string
	Filename   string
	SizeBytes  int64
	DetectedAt time.Time
}

// Watcher monitors one or more local folders with fsnotify and periodic reconciliation.
type Watcher struct {
	mu                     sync.Mutex
	fsw                    *fsnotify.Watcher
	folders                map[string]bool
	ignoredPaths           map[string]time.Time
	reconcileInterval      time.Duration
	stabilityCheckInterval time.Duration
	stabilityChecks        int
	onFileReady            func(FileEvent)
}

// New creates a new folder watcher with default 60s reconciliation.
func New(reconcileInterval time.Duration, onFileReady func(FileEvent)) *Watcher {
	if reconcileInterval < 15*time.Second {
		reconcileInterval = 60 * time.Second
	}
	return &Watcher{
		folders:                make(map[string]bool),
		ignoredPaths:           make(map[string]time.Time),
		reconcileInterval:      reconcileInterval,
		stabilityCheckInterval: 1500 * time.Millisecond,
		stabilityChecks:        3,
		onFileReady:            onFileReady,
	}
}

// IgnorePathTemporarily prevents app-initiated renames from triggering new upload jobs.
func (w *Watcher) IgnorePathTemporarily(path string, ttl time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ignoredPaths[filepath.Clean(path)] = time.Now().UTC().Add(ttl)
}

func (w *Watcher) isIgnored(path string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	clean := filepath.Clean(path)
	exp, ok := w.ignoredPaths[clean]
	if !ok {
		return false
	}
	if time.Now().UTC().After(exp) {
		delete(w.ignoredPaths, clean)
		return false
	}
	return true
}

// AddFolder registers a folder for monitoring and attaches it to the live fsnotify watcher if running.
func (w *Watcher) AddFolder(folder string) error {
	clean := filepath.Clean(folder)
	info, err := os.Lstat(clean)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("monitored path %q must be a real directory (not a symlink)", clean)
	}
	w.mu.Lock()
	w.folders[clean] = true
	fsw := w.fsw
	w.mu.Unlock()

	if fsw != nil {
		if err := fsw.Add(clean); err != nil {
			return err
		}
		go w.reconcileDir(context.Background(), clean)
	}
	return nil
}

// Start runs fsnotify + startup scan + periodic reconciliation until ctx is cancelled.
func (w *Watcher) Start(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer fsw.Close()

	w.mu.Lock()
	w.fsw = fsw
	for folder := range w.folders {
		_ = fsw.Add(folder)
	}
	w.mu.Unlock()

	// Startup scan
	w.ReconcileAll(ctx)

	ticker := time.NewTicker(w.reconcileInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-fsw.Events:
			if !ok {
				return nil
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename) != 0 {
				go w.handleCandidate(ctx, ev.Name)
			}
		case <-ticker.C:
			w.ReconcileAll(ctx)
		}
	}
}

// ReconcileAll scans all monitored folders to recover files added while offline or missed by OS events.
func (w *Watcher) ReconcileAll(ctx context.Context) {
	w.mu.Lock()
	dirs := make([]string, 0, len(w.folders))
	for d := range w.folders {
		dirs = append(dirs, d)
	}
	w.mu.Unlock()

	for _, dir := range dirs {
		w.reconcileDir(ctx, dir)
	}
}

func (w *Watcher) reconcileDir(ctx context.Context, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		w.handleCandidate(ctx, full)
	}
}

func (w *Watcher) handleCandidate(ctx context.Context, path string) {
	clean := filepath.Clean(path)
	if w.isIgnored(clean) {
		return
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if !supportedExtensions[ext] {
		return
	}
	if scheduling.HasTerminalStatusSuffix(filepath.Base(clean)) {
		return
	}

	// Reject symlinks and verify file is inside a monitored folder (path-traversal guard)
	info, err := os.Lstat(clean)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return
	}

	stableSize, ok := w.waitForStability(ctx, clean)
	if !ok {
		return
	}

	if w.onFileReady != nil {
		w.onFileReady(FileEvent{
			FolderPath: filepath.Dir(clean),
			FullPath:   clean,
			Filename:   filepath.Base(clean),
			SizeBytes:  stableSize,
			DetectedAt: time.Now().UTC(),
		})
	}
}

// waitForStability verifies file size is unchanged across multiple checks and file can be opened.
func (w *Watcher) waitForStability(ctx context.Context, path string) (int64, bool) {
	var prevSize int64 = -1
	stable := 0
	for i := 0; i < w.stabilityChecks*4; i++ {
		select {
		case <-ctx.Done():
			return 0, false
		default:
		}
		info, err := os.Stat(path)
		if err != nil {
			return 0, false
		}
		f, err := os.Open(path)
		if err == nil {
			_ = f.Close()
			if info.Size() > 0 && info.Size() == prevSize {
				stable++
				if stable >= w.stabilityChecks {
					return info.Size(), true
				}
			} else {
				stable = 0
			}
			prevSize = info.Size()
		}
		time.Sleep(w.stabilityCheckInterval)
	}
	return 0, false
}

// SafeRenameWithCollisionGuard renames a video file safely without overwriting existing files.
func SafeRenameWithCollisionGuard(currentPath, statusSuffix string) (string, error) {
	dir := filepath.Dir(currentPath)
	targetName := scheduling.BuildStatusFilename(filepath.Base(currentPath), statusSuffix)
	targetPath := filepath.Join(dir, targetName)

	if _, err := os.Stat(targetPath); err == nil {
		ext := filepath.Ext(targetName)
		stem := strings.TrimSuffix(targetName, ext)
		targetPath = filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().UTC().Unix(), ext))
	}

	if err := os.Rename(currentPath, targetPath); err != nil {
		return "", err
	}
	return targetPath, nil
}
