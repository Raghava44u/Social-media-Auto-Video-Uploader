# API Documentation

See the OpenAPI 3.1 specification at [../packages/contracts/openapi.yaml](../packages/contracts/openapi.yaml).

Base URL: `http://localhost:8080/api/v1`

Key groups:
- `/public/*`: Plans and latest Windows release metadata.
- `/auth/*`: Registration, Argon2id login, Super Admin bootstrap, TOTP MFA setup & verification.
- `/tenant/*`, `/devices/*`, `/videos/*`, `/events/stream`: Strictly tenant-isolated customer dashboard & SSE real-time stream.
- `/ai/analyze`, `/duplicate/check`: Centralized metadata generation, moderation, and Layer 5 duplicate verification.
- `/billing/*`, `/webhooks/razorpay`: Razorpay checkout, signature verification, and idempotent webhooks.
- `/admin/*`: MFA-gated Super Admin overview, tenant management, P&L CSV export, and kill switches.
