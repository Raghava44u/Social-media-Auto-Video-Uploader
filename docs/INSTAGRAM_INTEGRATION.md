# Instagram Integration

Implemented in `integrations/instagram/client.go` using the official **Meta Instagram Graph API**.
- Supports **Instagram Business** and **Creator** accounts only (`ValidateProfessionalAccount`). Personal accounts are rejected with guidance on switching to a professional account.
- Uses `REELS` media containers (`/{ig-user-id}/media`) and `/{ig-user-id}/media_publish`.
- Requires Meta App Review (`instagram_business_basic`, `instagram_business_content_publish`) before public commercial launch.
