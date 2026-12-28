# Business Model & Profitability

Implemented in `backend/internal/analytics/profit.go` using integer paise.
- Introductory plans: Free Trial (₹0, 3 total), Starter (₹49/mo, 15/mo), Creator (₹99/mo, 40/mo), Pro (₹199/mo, 100/mo).
- Operating Profit Before Tax = `Gross Revenue - Refunds - Payment Fees - AI Expenses - Hosting - Storage - Notifications - Other Operating Expenses`.
- Tracks progress toward the ₹10,000/month operating profit target and alerts when a tenant's AI costs reach 80%+ of revenue.
