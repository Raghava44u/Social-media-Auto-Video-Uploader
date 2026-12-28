package db

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// LocalDB wraps SQLite in WAL mode for crash-safe local state and job recovery.
type LocalDB struct {
	Conn *sql.DB
}

// OpenSQLite opens or creates the local SQLite database with WAL mode and foreign keys enabled.
func OpenSQLite(path string) (*LocalDB, error) {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("sqlite pragma %q failed: %w", p, err)
		}
	}

	l := &LocalDB{Conn: conn}
	if err := l.migrate(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return l, nil
}

func (l *LocalDB) Close() error {
	return l.Conn.Close()
}

func (l *LocalDB) migrate() error {
	schema := `
	CREATE TABLE IF NOT EXISTS local_files (
		id TEXT PRIMARY KEY,
		folder_path TEXT NOT NULL,
		original_filename TEXT NOT NULL,
		current_filename TEXT NOT NULL,
		full_path TEXT NOT NULL UNIQUE,
		file_size_bytes INTEGER NOT NULL DEFAULT 0,
		duration_seconds REAL NOT NULL DEFAULT 0,
		resolution TEXT NOT NULL DEFAULT '',
		sha256_hash TEXT NOT NULL DEFAULT '',
		detected_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS file_fingerprints (
		id TEXT PRIMARY KEY,
		file_id TEXT NOT NULL REFERENCES local_files(id) ON DELETE CASCADE,
		sha256_hash TEXT NOT NULL,
		perceptual_hashes_json TEXT NOT NULL DEFAULT '[]',
		audio_fingerprint TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_fp_sha256 ON file_fingerprints(sha256_hash);

	CREATE TABLE IF NOT EXISTS local_jobs (
		id TEXT PRIMARY KEY,
		file_id TEXT NOT NULL REFERENCES local_files(id) ON DELETE CASCADE,
		state TEXT NOT NULL,
		scheduled_publish_at TEXT,
		youtube_status TEXT NOT NULL DEFAULT 'pending',
		youtube_media_id TEXT NOT NULL DEFAULT '',
		youtube_url TEXT NOT NULL DEFAULT '',
		instagram_status TEXT NOT NULL DEFAULT 'pending',
		instagram_media_id TEXT NOT NULL DEFAULT '',
		instagram_url TEXT NOT NULL DEFAULT '',
		metadata_json TEXT NOT NULL DEFAULT '{}',
		compliance_decision TEXT NOT NULL DEFAULT 'PENDING',
		compliance_reasons_json TEXT NOT NULL DEFAULT '[]',
		failure_reason TEXT NOT NULL DEFAULT '',
		retry_count INTEGER NOT NULL DEFAULT 0,
		upload_progress_pct INTEGER NOT NULL DEFAULT 0,
		needs_rename INTEGER NOT NULL DEFAULT 0,
		target_rename_suffix TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS local_upload_history (
		id TEXT PRIMARY KEY,
		platform TEXT NOT NULL,
		destination_account_id TEXT NOT NULL,
		sha256_hash TEXT NOT NULL,
		platform_media_id TEXT NOT NULL,
		published_at TEXT NOT NULL,
		UNIQUE(platform, destination_account_id, sha256_hash)
	);

	CREATE TABLE IF NOT EXISTS local_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS sync_queue (
		id TEXT PRIMARY KEY,
		event_type TEXT NOT NULL,
		payload_json TEXT NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL
	);
	`
	_, err := l.Conn.Exec(schema)
	return err
}

// HasLocalUpload checks Layer 2+5 local upload history for an identical SHA-256 on a destination.
func (l *LocalDB) HasLocalUpload(platform, accountID, sha256Hash string) (bool, error) {
	var count int
	err := l.Conn.QueryRow(
		`SELECT COUNT(1) FROM local_upload_history WHERE platform = ? AND destination_account_id = ? AND sha256_hash = ?`,
		platform, accountID, sha256Hash,
	).Scan(&count)
	return count > 0, err
}

// RecordLocalUpload inserts a confirmed upload into local_upload_history idempotently.
func (l *LocalDB) RecordLocalUpload(id, platform, accountID, sha256Hash, mediaID string) error {
	_, err := l.Conn.Exec(
		`INSERT OR IGNORE INTO local_upload_history (id, platform, destination_account_id, sha256_hash, platform_media_id, published_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		id, platform, accountID, sha256Hash, mediaID, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// SetSetting persists a local desktop setting.
func (l *LocalDB) SetSetting(key, value string) error {
	_, err := l.Conn.Exec(
		`INSERT INTO local_settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, value, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// GetSetting retrieves a local desktop setting.
func (l *LocalDB) GetSetting(key string) (string, error) {
	var val string
	err := l.Conn.QueryRow(`SELECT value FROM local_settings WHERE key = ?`, key).Scan(&val)
	return val, err
}
