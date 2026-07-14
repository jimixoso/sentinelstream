package scorer

import (
	"context"
	"testing"
)

func testConfig() ScoreConfig {
	return ScoreConfig{
		MaxTxLast60s:              10,
		HighAmountThresholdCents:  100_000,
		BlockedMerchantCategories: map[string]bool{"crypto": true},
		HighRiskCountries:         map[string]bool{"XX": true},
	}
}

func testMerchant() Merchant {
	return Merchant{ID: "merch-1", Category: "grocery", Country: "US"}
}

func TestConsume_NormalSwipeApproves(t *testing.T) {
	store := NewInMemoryProfileStore()
	swipe := IngestedSwipe{CardHash: "abc", AmountCents: 2000, Timestamp: 1_700_000_000_000, GeoLat: 40.71, GeoLng: -74.00}

	result, err := Consume(context.Background(), store, swipe, testMerchant(), testConfig())
	if err != nil {
		t.Fatalf("Consume returned error: %v", err)
	}
	if result.DeadLettered {
		t.Fatal("expected DeadLettered = false")
	}
	if result.Decision.Decision != DecisionApprove {
		t.Errorf("Decision = %q, want %q", result.Decision.Decision, DecisionApprove)
	}
	if len(result.Decision.Reasons) != 0 {
		t.Errorf("Reasons = %v, want empty", result.Decision.Reasons)
	}
}

func TestConsume_HighAmountFlagsForReview(t *testing.T) {
	store := NewInMemoryProfileStore()
	swipe := IngestedSwipe{CardHash: "abc", AmountCents: 200_000, Timestamp: 1_700_000_000_000, GeoLat: 40.71, GeoLng: -74.00}

	result, err := Consume(context.Background(), store, swipe, testMerchant(), testConfig())
	if err != nil {
		t.Fatalf("Consume returned error: %v", err)
	}
	if result.Decision.Decision != DecisionReview {
		t.Errorf("Decision = %q, want %q", result.Decision.Decision, DecisionReview)
	}
	if len(result.Decision.Reasons) != 1 || result.Decision.Reasons[0] != "high_amount" {
		t.Errorf("Reasons = %v, want [high_amount]", result.Decision.Reasons)
	}
	if len(result.Signals) != 1 || result.Signals[0].SignalType != "high_amount" || result.Signals[0].Severity != "medium" {
		t.Errorf("Signals = %+v, want one high_amount/medium signal", result.Signals)
	}
}

func TestConsume_DeadLetteredEventIsNotRecordedOrScored(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()
	must(t, store.Record(ctx, IngestedSwipe{CardHash: "abc", Timestamp: 1_700_000_000_000, GeoLat: 1, GeoLng: 1}))

	lateSwipe := IngestedSwipe{CardHash: "abc", Timestamp: 1_700_000_000_000 - 5*60*1000, GeoLat: 1, GeoLng: 1}
	result, err := Consume(ctx, store, lateSwipe, testMerchant(), testConfig())
	if err != nil {
		t.Fatalf("Consume returned error: %v", err)
	}
	if !result.DeadLettered {
		t.Fatal("expected DeadLettered = true for event beyond the watermark window")
	}

	profile, err := store.Get(ctx, "abc", 1_700_000_000_000)
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if profile.TxCountLast60s != 1 {
		t.Errorf("TxCountLast60s = %d, want 1 (dead-lettered event must not be recorded)", profile.TxCountLast60s)
	}
}

func TestConsume_VelocitySpikeCountsTheTriggeringSwipeItself(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()
	cfg := testConfig() // MaxTxLast60s = 10

	base := int64(1_700_000_000_000)
	var last ConsumeResult
	for i := 0; i < 10; i++ {
		swipe := IngestedSwipe{CardHash: "abc", AmountCents: 1000, Timestamp: base + int64(i)*1000, GeoLat: 40.71, GeoLng: -74.00}
		result, err := Consume(ctx, store, swipe, testMerchant(), cfg)
		if err != nil {
			t.Fatalf("Consume swipe %d returned error: %v", i, err)
		}
		last = result
	}
	// The 10th swipe in the window is the one that pushes the running count
	// to 10, which is not > MaxTxLast60s=10 - it must not fire yet.
	if last.Decision.Decision != DecisionApprove {
		t.Fatalf("swipe 10: Decision = %q, want %q (count=10 must not exceed max=10)", last.Decision.Decision, DecisionApprove)
	}

	// The 11th swipe within the window pushes the count to 11, exceeding max=10.
	swipe11 := IngestedSwipe{CardHash: "abc", AmountCents: 1000, Timestamp: base + 10_000, GeoLat: 40.71, GeoLng: -74.00}
	result11, err := Consume(ctx, store, swipe11, testMerchant(), cfg)
	if err != nil {
		t.Fatalf("Consume swipe 11 returned error: %v", err)
	}
	found := false
	for _, r := range result11.Decision.Reasons {
		if r == "velocity_spike" {
			found = true
		}
	}
	if !found {
		t.Errorf("swipe 11: Reasons = %v, want velocity_spike present", result11.Decision.Reasons)
	}
}

func TestConsume_ImpossibleTravelFlagged(t *testing.T) {
	store := NewInMemoryProfileStore()
	ctx := context.Background()
	base := int64(1_700_000_000_000)

	nyc := IngestedSwipe{CardHash: "abc", AmountCents: 1000, Timestamp: base, GeoLat: 40.71, GeoLng: -74.00}
	must(t, ignoreErr(Consume(ctx, store, nyc, testMerchant(), testConfig())))

	paris := IngestedSwipe{CardHash: "abc", AmountCents: 1000, Timestamp: base + 4000, GeoLat: 48.85, GeoLng: 2.35}
	result, err := Consume(ctx, store, paris, testMerchant(), testConfig())
	if err != nil {
		t.Fatalf("Consume returned error: %v", err)
	}
	found := false
	for _, r := range result.Decision.Reasons {
		if r == "impossible_travel" {
			found = true
		}
	}
	if !found {
		t.Errorf("Reasons = %v, want impossible_travel present", result.Decision.Reasons)
	}
}

func ignoreErr(_ ConsumeResult, err error) error { return err }
