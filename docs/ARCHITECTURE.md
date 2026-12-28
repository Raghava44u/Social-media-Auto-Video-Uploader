# Architecture Overview

## High-Level System Diagram

```text
PUBLIC WEBSITE (SvelteKit :5173)    CUSTOMER PORTAL (SvelteKit :5174)    SUPER ADMIN (SvelteKit :5175)
             \                                    |                                    /
              +-----------------------------------+-----------------------------------+
                                                  | HTTPS / REST / SSE
                                     CENTRALIZED GO BACKEND (Gin :8080)
                                     - Auth, Tenant Isolation, MFA, RBAC
                                     - AI Metadata & Moderation (OpenAI)
                                     - Compliance Engine & Rate Limiting
                                     - Razorpay Billing & P&L Analytics
                                     - PostgreSQL (37 normalized tables)
                                                  ^
                                                  | HTTPS Sync + SSE
                                    WINDOWS DESKTOP AGENT (Go + Wails + Svelte)
                                    - fsnotify + 60s Reconciliation
                                    - SQLite WAL + DPAPI Credentials
                                    - FFmpeg / FFprobe + Faster-Whisper CPU
                                    - Sequential YouTube & Instagram Uploader
```

## Persistent Job State Machine

`DETECTED` → `WAITING_FOR_FILE_STABILITY` → `VALIDATING` → `DUPLICATE_CHECK` → `CREDIT_RESERVED` → `EXTRACTING_CONTENT` → `TRANSCRIBING` → `GENERATING_METADATA` → `COMPLIANCE_CHECK` → `READY` → `QUEUED` → `UPLOADING` → `UPLOAD_ACCEPTED` → `SCHEDULED` → `PUBLISHED` → `COMPLETED`.

Exception states: `DUPLICATE`, `REVIEW_REQUIRED`, `RETRY_PENDING`, `AUTH_REQUIRED`, `QUOTA_PAUSED`, `SUBSCRIPTION_PAUSED`, `CANCELLED`, `FAILED`, `RECONCILIATION_REQUIRED`.
