# Developer Setup

## Prerequisites
- Go 1.24+
- Node.js 22+ & npm
- PostgreSQL 16 (or Docker Compose)
- Optional for live local media processing: `ffmpeg`, `ffprobe`, Python `faster-whisper`, NSIS (`makensis`)

## Running Locally
1. Copy `.env.example` to `.env` and set secrets.
2. Start backend API: `cd backend && go run ./cmd/api`
3. Start website: `cd apps/website && npm install && npm run dev`
4. Start customer portal: `cd apps/customer-portal && npm install && npm run dev`
5. Start super admin: `cd apps/super-admin && npm install && npm run dev`
6. Run all Go tests: `cd backend && go test ./... && cd ../apps/desktop-windows && go test ./...`
