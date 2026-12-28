# Database Design

## Centralized PostgreSQL (`backend/migrations/`)

- `000001_init.up.sql` creates all 37 normalized tables with UTC `TIMESTAMPTZ`, integer paise (`BIGINT`) monetary fields, foreign keys, and tenant-scoped indexes.
- `000002_seed_plans.up.sql` seeds `roles`, `plans`, `plan_versions` (Free Trial ₹0, Starter ₹49, Creator ₹99, Pro ₹199), `provider_pricing`, `system_settings`, and `application_releases`.

## Local Windows SQLite (`apps/desktop-windows/internal/db/sqlite.go`)

- Runs in `PRAGMA journal_mode=WAL;` with `PRAGMA foreign_keys=ON;`.
- Tables: `local_files`, `file_fingerprints`, `local_jobs`, `local_upload_history`, `local_settings`, `sync_queue`.
