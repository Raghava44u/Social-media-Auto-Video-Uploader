package analytics

import "testing"

func TestCalculateProfitTarget(t *testing.T) {
	// Illustrative planning scenario: ₹28,170 revenue, ₹15,845 costs -> ₹12,325 profit (>= ₹10,000 target)
	summary := CalculateProfit(ProfitInput{
		GrossRevenuePaise:    2817000,
		PaymentFeesPaise:     84500,
		AIExpensesPaise:      1350000,
		HostingExpensesPaise: 150000,
		MonthlyTargetPaise:   1000000,
	})
	if summary.OperatingProfitPaise != 1232500 {
		t.Fatalf("got profit %d paise, want 1232500", summary.OperatingProfitPaise)
	}
	if !summary.TargetAchieved {
		t.Fatalf("expected TargetAchieved=true")
	}

	tp := EvaluateTenantProfitability("t1", 4900, 4200)
	if !tp.CostAlert {
		t.Fatalf("expected CostAlert=true when AI cost >= 80%% of revenue")
	}
}
