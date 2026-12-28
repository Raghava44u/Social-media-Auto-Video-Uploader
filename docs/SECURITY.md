# Security Architecture

- **Passwords**: Argon2id (`m=65536, t=3, p=2`).
- **OAuth & MFA Secrets**: AES-256-GCM at rest (`backend/internal/security/crypto.go`) and Windows DPAPI locally (`apps/desktop-windows/internal/credentials/cred_windows.go`).
- **Tenant Isolation**: Every query and SSE event stream is scoped by authenticated `tenant_id`; cross-tenant header spoofing or resource access returns `403 Forbidden`.
- **Super Admin MFA**: TOTP setup/verification with enforced MFA in production.
- **Media & Prompt Safety**: FFmpeg/FFprobe invoked with safe argument arrays (no shell interpolation); symlink & path-traversal rejection in watcher; prompt-injection sanitization in transcripts.
