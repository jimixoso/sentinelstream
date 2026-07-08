package scorer

import "testing"

func TestCheckHighAmount_FiresAboveThreshold(t *testing.T) {
	swipe := IngestedSwipe{AmountCents: 500_00} // $500
	sig := CheckHighAmount(swipe, 250_00)        // $250 threshold

	if sig == nil {
		t.Fatal("expected high_amount signal to fire, got nil")
	}
	if sig.SignalType != "high_amount" {
		t.Errorf("SignalType = %q, want %q", sig.SignalType, "high_amount")
	}
}

func TestCheckHighAmount_NoFireAtOrBelowThreshold(t *testing.T) {
	cases := []int64{250_00, 100_00, 0}
	for _, amount := range cases {
		swipe := IngestedSwipe{AmountCents: amount}
		sig := CheckHighAmount(swipe, 250_00)
		if sig != nil {
			t.Errorf("amount=%d: expected no signal, got %+v", amount, sig)
		}
	}
}
