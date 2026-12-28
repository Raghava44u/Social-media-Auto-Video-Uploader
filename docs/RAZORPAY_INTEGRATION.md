# Razorpay Integration

Implemented in `integrations/razorpay/client.go` and `backend/internal/api/router.go`.
- Supports INR plans in integer paise: Free Trial (₹0 / 3 videos), Starter (₹49 / 15/mo), Creator (₹99 / 40/mo), Pro (₹199 / 100/mo).
- Verifies checkout signatures (`HMAC-SHA256`) and webhook signatures (`X-Razorpay-Signature`) with idempotent `payment_events` deduplication.
- Supports `test` and `live` modes separately.
