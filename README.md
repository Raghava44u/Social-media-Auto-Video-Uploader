# Social Media Auto Video Uploader

**Create your videos. Drop them into a folder. We handle everything else.**

A multi-tenant, AI-powered SaaS product with a Windows 10/11 (64-bit) desktop application, centralized Go/Gin backend, PostgreSQL database, Customer Web Portal, Public Marketing & Download Website, and MFA-protected Super Admin Portal.

## Key Capabilities

- **Automatic Local Folder Monitoring**: `fsnotify` + configurable 60s reconciliation + multi-check file stability.
- **Local Video Understanding**: FFmpeg & FFprobe validation + Faster-Whisper CPU transcription + scene frame sampling. Full video files stay on the customer's Windows PC.
- **Filename-Based Scheduling**: `DD_MM_YY.mp4`, `DD_MM_YY_1.mp4`, `DD_MM_YYYY.mp4` with timezone-aware UTC conversion and sequential same-date spacing (default 3 minutes, minimum 2 minutes).
- **5-Layer Duplicate Prevention**: Filename status, SHA-256 content hash, perceptual visual dHash, audio fingerprint, and centralized/local upload history.
- **Channel Protection Engine**: `GREEN` / `YELLOW` / `RED` compliance checks with OpenAI Moderation and prompt-injection sanitization.
- **Official APIs Only**: YouTube Data API v3 (OAuth PKCE + resumable upload + advance scheduling) and Meta Instagram Graph API (Business/Creator Reels).
- **Commercial SaaS & Profitability**: Razorpay billing (Free Trial ₹0, Starter ₹49, Creator ₹99, Pro ₹199), integer paise accounting, and ₹10,000/month operating profit target tracking.

## Quick Start

See [docs/DEVELOPER_SETUP.md](docs/DEVELOPER_SETUP.md) and [docs/PROGRESS.md](docs/PROGRESS.md).
