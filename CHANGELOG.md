# Changelog

All notable changes to **Social Media Auto Video Uploader** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Initial multi-tenant SaaS architecture (Go + Gin backend, PostgreSQL migrations, background workers).
- Windows desktop application (Go + Wails + Svelte + TypeScript + SQLite WAL + fsnotify + FFmpeg/FFprobe + Faster-Whisper).
- Filename-based scheduling (`DD_MM_YY.mp4`, `DD_MM_YY_N.mp4`, `DD_MM_YYYY.mp4`) with configurable timezone and publication time.
- Multi-video same-date sequential scheduling with configurable interval (default 3 minutes, minimum 2 minutes).
- 5-layer duplicate video prevention (filename status, SHA-256 content hash, perceptual visual hash, Chromaprint audio fingerprint, centralized upload history).
- Automatic filename status updates (`_uploaded`, `_scheduled`, `_youtube_uploaded`, `_instagram_uploaded`, `_review`, `_failed`, `_duplicate`).
- Channel Protection and Compliance Engine (GREEN / YELLOW / RED) with OpenAI Moderation.
- YouTube Data API v3 and Meta Instagram Graph API integrations (official OAuth + resumable upload).
- Razorpay subscription billing (Free Trial, Starter ₹49, Creator ₹99, Pro ₹199) with webhook idempotency.
- Real-time customer dashboard (Wails events on desktop, WebSocket/SSE on web portal) with publishing calendar.
- Dedicated Super Admin portal with MFA, P&L / ₹10,000 profit target tracking, tenant management, and emergency kill switches.
- Public marketing and Windows download website.
- NSIS Windows installer (`Social-Media-Auto-Video-Uploader-Setup-x64.exe`) and GitHub Actions CI/CD workflows.
