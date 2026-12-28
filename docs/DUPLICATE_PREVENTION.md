# Duplicate Prevention

Five independent layers:
1. **Filename status**: Ignores `_uploaded`, `_scheduled`, `_duplicate` files.
2. **Exact SHA-256 content hash**: Detects identical video bytes even when renamed or moved.
3. **Visual perceptual dHash**: 64-bit difference hash over sampled frames (`apps/desktop-windows/internal/fingerprint/fingerprint.go`).
4. **Audio fingerprint**: Stored in `video_fingerprints` / `file_fingerprints` for near-duplicate detection (held for `REVIEW_REQUIRED`, never auto-rejected as exact duplicate).
5. **Centralized & Local Upload History**: Unique constraints on `(tenant_id, platform, destination_account_id, sha256_hash)`.
