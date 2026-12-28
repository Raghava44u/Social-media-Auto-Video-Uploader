# YouTube Integration

Implemented in `integrations/youtube/client.go` using the official **YouTube Data API v3**.
- Google OAuth 2.0 with PKCE (`S256`) and offline refresh tokens.
- Resumable upload initiation (`uploadType=resumable&part=snippet,status`).
- Advance scheduling uploads videos as `privacyStatus: "private"` with RFC3339 `publishAt`.
- Respects quota tracking (1600 units/upload) and requires Google OAuth verification & YouTube API compliance audit before public commercial launch.
