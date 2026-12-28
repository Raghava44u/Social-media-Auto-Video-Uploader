package analytics

// ProfitSummary represents the SaaS P&L statement in integer paise.
type ProfitSummary struct {
	GrossRevenuePaise        int64   `json:"gross_revenue_paise"`
	RefundsPaise             int64   `json:"refunds_paise"`
	PaymentFeesPaise         int64   `json:"payment_fees_paise"`
	AIExpensesPaise          int64   `json:"ai_expenses_paise"`
	HostingExpensesPaise     int64   `json:"hosting_expenses_paise"`
	StorageExpensesPaise     int64   `json:"storage_expenses_paise"`
	NotificationExpensePaise int64   `json:"notification_expenses_paise"`
	OtherExpensesPaise       int64   `json:"other_expenses_paise"`
	TotalExpensesPaise       int64   `json:"total_expenses_paise"`
	OperatingProfitPaise     int64   `json:"operating_profit_paise"`
	ProfitMarginPct          float64 `json:"profit_margin_pct"`
	MonthlyTargetPaise       int64   `json:"monthly_target_paise"`
	TargetProgressPct        float64 `json:"target_progress_pct"`
	TargetAchieved           bool    `json:"target_achieved"`
}

// ProfitInput holds raw financial inputs in integer paise.
type ProfitInput struct {
	GrossRevenuePaise        int64
	RefundsPaise             int64
	PaymentFeesPaise         int64
	AIExpensesPaise          int64
	HostingExpensesPaise     int64
	StorageExpensesPaise     int64
	NotificationExpensePaise int64
	OtherExpensesPaise       int64
	MonthlyTargetPaise       int64
}

// CalculateProfit computes Operating Profit Before Tax and ₹10,000 target progress.
func CalculateProfit(in ProfitInput) ProfitSummary {
	totalCosts := in.RefundsPaise +
		in.PaymentFeesPaise +
		in.AIExpensesPaise +
		in.HostingExpensesPaise +
		in.StorageExpensesPaise +
		in.NotificationExpensePaise +
		in.OtherExpensesPaise

	profit := in.GrossRevenuePaise - totalCosts

	var marginPct float64
	if in.GrossRevenuePaise > 0 {
		marginPct = (float64(profit) / float64(in.GrossRevenuePaise)) * 100.0
	}

	target := in.MonthlyTargetPaise
	if target <= 0 {
		target = 1000000 // ₹10,000.00 in paise
	}

	var targetPct float64
	if target > 0 {
		targetPct = (float64(profit) / float64(target)) * 100.0
	}

	return ProfitSummary{
		GrossRevenuePaise:        in.GrossRevenuePaise,
		RefundsPaise:             in.RefundsPaise,
		PaymentFeesPaise:         in.PaymentFeesPaise,
		AIExpensesPaise:          in.AIExpensesPaise,
		HostingExpensesPaise:     in.HostingExpensesPaise,
		StorageExpensesPaise:     in.StorageExpensesPaise,
		NotificationExpensePaise: in.NotificationExpensePaise,
		OtherExpensesPaise:       in.OtherExpensesPaise,
		TotalExpensesPaise:       totalCosts,
		OperatingProfitPaise:     profit,
		ProfitMarginPct:          marginPct,
		MonthlyTargetPaise:       target,
		TargetProgressPct:        targetPct,
		TargetAchieved:           profit >= target,
	}
}

// TenantProfitability evaluates per-tenant net margin and triggers an alert if AI costs >= 80% of revenue.
type TenantProfitability struct {
	TenantID         string `json:"tenant_id"`
	RevenuePaise     int64  `json:"revenue_paise"`
	AIExpensePaise   int64  `json:"ai_expense_paise"`
	NetProfitPaise   int64  `json:"net_profit_paise"`
	CostAlert        bool   `json:"cost_alert"`
	CostAlertMessage string `json:"cost_alert_message,omitempty"`
}

// EvaluateTenantProfitability computes a tenant's net margin and cost-overrun alert.
func EvaluateTenantProfitability(tenantID string, revenuePaise, aiExpensePaise int64) TenantProfitability {
	net := revenuePaise - aiExpensePaise
	alert := false
	msg := ""
	if revenuePaise == 0 && aiExpensePaise > 0 {
		alert = true
		msg = "Trial/unpaid tenant is incurring AI processing costs."
	} else if revenuePaise > 0 && aiExpensePaise*100 >= revenuePaise*80 {
		alert = true
		msg = "Tenant AI expenses have reached or exceeded 80% of subscription revenue."
	}
	return TenantProfitability{
		TenantID:         tenantID,
		RevenuePaise:     revenuePaise,
		AIExpensePaise:   aiExpensePaise,
		NetProfitPaise:   net,
		CostAlert:        alert,
		CostAlertMessage: msg,
	}
}
