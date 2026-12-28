# Channel Protection Engine

Implemented in `backend/internal/compliance/engine.go`.
- Evaluates format validity, exact/near duplicates, OpenAI Moderation flags, prompt-injection patterns in transcripts, metadata limits, ownership confirmation, account authorization, and quota/rate limits.
- Produces `GREEN` (proceed), `YELLOW` (hold for customer review), or `RED` (hard stop; never auto-retried).
