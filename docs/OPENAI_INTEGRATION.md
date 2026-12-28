# OpenAI Integration

Implemented in `integrations/openai/client.go`.
- Keeps `OPENAI_API_KEY` exclusively on the centralized backend.
- Receives only compressed transcripts and low-detail sampled frames (never full videos).
- Generates YouTube + Instagram metadata in a single structured JSON response.
- Runs OpenAI Moderation API checks and tracks input, cached, and output tokens with estimated INR cost in paise.
