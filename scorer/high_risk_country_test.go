package scorer

import "testing"

func TestCheckHighRiskCountry_FiresOnHighRiskCountry(t *testing.T) {
	highRisk := map[string]bool{"XX": true}
	merchant := Merchant{Country: "XX"}

	sig := CheckHighRiskCountry(merchant, highRisk)

	if sig == nil {
		t.Fatal("expected high_risk_country signal to fire, got nil")
	}
	if sig.SignalType != "high_risk_country" {
		t.Errorf("SignalType = %q, want %q", sig.SignalType, "high_risk_country")
	}
}

func TestCheckHighRiskCountry_NoFireOnNormalCountry(t *testing.T) {
	highRisk := map[string]bool{"XX": true}
	merchant := Merchant{Country: "US"}

	sig := CheckHighRiskCountry(merchant, highRisk)

	if sig != nil {
		t.Errorf("expected no signal, got %+v", sig)
	}
}
