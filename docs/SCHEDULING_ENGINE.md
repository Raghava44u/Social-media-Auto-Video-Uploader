# Scheduling Engine

Implemented in `backend/internal/scheduling/scheduler.go`.
- Strictly parses `DD_MM_YY.mp4`, `DD_MM_YY_1.mp4`, and `DD_MM_YYYY.mp4`.
- Rejects invalid calendar dates (`31_02_26.mp4`, `45_12_26.mp4`, `random-video.mp4`).
- Converts configured customer timezone & publish time (default `Asia/Kolkata`, `18:00`) to UTC.
- Moves past-date videos into `REVIEW_REQUIRED` for customer rescheduling.
- Spaces multiple videos on the same date sequentially (default 3 minutes, minimum 2 minutes) per destination queue.
