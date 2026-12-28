# Deployment Guide

1. Provision PostgreSQL 16 and run `backend/migrations/000001_init.up.sql` and `000002_seed_plans.up.sql`.
2. Configure `.env` from `.env.example` with production secrets.
3. Run `docker compose up -d --build` (uses `deployments/Dockerfile.backend`, `Dockerfile.worker`, `Dockerfile.sveltekit`).
4. Place behind an HTTPS reverse proxy (TLS 1.2+/1.3).
