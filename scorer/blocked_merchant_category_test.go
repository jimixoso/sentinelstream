package scorer

import "testing"

func TestCheckBlockedMerchantCategory_FiresOnBlockedCategory(t *testing.T) {
	blocked := map[string]bool{"crypto": true}
	merchant := Merchant{Category: "crypto"}

	sig := CheckBlockedMerchantCategory(merchant, blocked)

	if sig == nil {
		t.Fatal("expected blocked_merchant_category signal to fire, got nil")
	}
	if sig.SignalType != "blocked_merchant_category" {
		t.Errorf("SignalType = %q, want %q", sig.SignalType, "blocked_merchant_category")
	}
}

func TestCheckBlockedMerchantCategory_NoFireOnAllowedCategory(t *testing.T) {
	blocked := map[string]bool{"crypto": true}
	allowed := []string{"grocery", "restaurant", "electronics", "travel", "atm"}

	for _, category := range allowed {
		merchant := Merchant{Category: category}
		sig := CheckBlockedMerchantCategory(merchant, blocked)
		if sig != nil {
			t.Errorf("category=%q: expected no signal, got %+v", category, sig)
		}
	}
}
