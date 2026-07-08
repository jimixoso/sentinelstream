package scorer

import "fmt"

// CheckBlockedMerchantCategory fires when the merchant's category is in the
// caller-supplied blocklist. The blocklist is a parameter, not a hard-coded
// constant, so the deployed set of blocked categories can change without a
// code change to the signal itself (GOVERNANCE.md: changing what a signal
// detects requires approval, but the operator-configured blocklist contents
// are a config concern, not a detection-logic concern).
func CheckBlockedMerchantCategory(merchant Merchant, blockedCategories map[string]bool) *FraudSignal {
	if !blockedCategories[merchant.Category] {
		return nil
	}
	return &FraudSignal{
		SignalType: "blocked_merchant_category",
		Severity:   "high",
		Details:    fmt.Sprintf("merchant_category=%q is blocked", merchant.Category),
	}
}
