package scorer

import "fmt"

// CheckHighRiskCountry fires when the merchant's country is in the
// caller-supplied high-risk set (see CheckBlockedMerchantCategory for why
// this is a parameter rather than a package constant).
func CheckHighRiskCountry(merchant Merchant, highRiskCountries map[string]bool) *FraudSignal {
	if !highRiskCountries[merchant.Country] {
		return nil
	}
	return &FraudSignal{
		SignalType: "high_risk_country",
		Severity:   "medium",
		Details:    fmt.Sprintf("merchant_country=%q is high-risk", merchant.Country),
	}
}
