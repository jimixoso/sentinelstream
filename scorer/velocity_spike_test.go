package scorer

import "testing"

func TestCheckVelocitySpike_FiresAboveThreshold(t *testing.T) {
	profile := CardStateProfile{CardHash: "abc", TxCountLast60s: 12}

	sig := CheckVelocitySpike(profile, 10)

	if sig == nil {
		t.Fatal("expected velocity_spike signal to fire, got nil")
	}
	if sig.SignalType != "velocity_spike" {
		t.Errorf("SignalType = %q, want %q", sig.SignalType, "velocity_spike")
	}
}

func TestCheckVelocitySpike_NoFireAtOrBelowThreshold(t *testing.T) {
	cases := []int{10, 3, 0}
	for _, count := range cases {
		profile := CardStateProfile{CardHash: "abc", TxCountLast60s: count}
		sig := CheckVelocitySpike(profile, 10)
		if sig != nil {
			t.Errorf("count=%d: expected no signal, got %+v", count, sig)
		}
	}
}
