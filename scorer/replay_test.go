package scorer

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

// replayEvent pairs a swipe with the merchant it was made at - Consume
// needs both, and a fixed event log needs to pin merchant identity per
// event, not just card/amount/location.
type replayEvent struct {
	swipe    IngestedSwipe
	merchant Merchant
}

// fixedEventLog is a hand-built sequence covering: an ordinary approve, a
// velocity burst (11 rapid swipes on one card exceeding MaxTxLast60s=10),
// and an impossible-travel pair (NYC then Paris 4s apart) on a second
// card - the same two attack patterns prd_fraud_final.md §7's live demo
// triggers via /api/v1/sim/strike, replayed here as a fixed log instead of
// live-generated.
func fixedEventLog() []replayEvent {
	grocery := Merchant{ID: "merch-grocery", Category: "grocery", Country: "US"}
	base := int64(1_700_000_000_000)

	var events []replayEvent

	// Ordinary approve.
	events = append(events, replayEvent{
		swipe:    IngestedSwipe{EventID: "evt-1", CardHash: "card-a", AmountCents: 1500, Timestamp: base, GeoLat: 40.71, GeoLng: -74.00},
		merchant: grocery,
	})

	// Velocity burst on card-b: 11 swipes 1s apart, all within the 60s window.
	for i := 0; i < 11; i++ {
		events = append(events, replayEvent{
			swipe:    IngestedSwipe{EventID: fmt.Sprintf("evt-burst-%d", i), CardHash: "card-b", AmountCents: 500, Timestamp: base + int64(i)*1000, GeoLat: 40.71, GeoLng: -74.00},
			merchant: grocery,
		})
	}

	// Impossible-travel pair on card-c: NYC then Paris 4s later.
	events = append(events, replayEvent{
		swipe:    IngestedSwipe{EventID: "evt-travel-1", CardHash: "card-c", AmountCents: 2000, Timestamp: base, GeoLat: 40.71, GeoLng: -74.00},
		merchant: grocery,
	})
	events = append(events, replayEvent{
		swipe:    IngestedSwipe{EventID: "evt-travel-2", CardHash: "card-c", AmountCents: 2000, Timestamp: base + 4000, GeoLat: 48.85, GeoLng: 2.35},
		merchant: grocery,
	})

	return events
}

func runReplay(t *testing.T) []ConsumeResult {
	t.Helper()
	store := NewInMemoryProfileStore()
	cfg := ScoreConfig{
		MaxTxLast60s:              10,
		HighAmountThresholdCents:  100_000,
		BlockedMerchantCategories: map[string]bool{"crypto": true},
		HighRiskCountries:         map[string]bool{"XX": true},
	}

	var results []ConsumeResult
	for _, e := range fixedEventLog() {
		result, err := Consume(context.Background(), store, e.swipe, e.merchant, cfg)
		if err != nil {
			t.Fatalf("Consume(%s) returned error: %v", e.swipe.EventID, err)
		}
		results = append(results, result)
	}
	return results
}

// TestReplay_DeterministicAcrossRuns pins the scorer as a pure function of
// (event, prior state): replaying the same fixed event log against a fresh
// store must produce byte-identical decisions every time, not just
// "worked once on stage" (prd_fraud_final.md §8 deep-cut success metric).
func TestReplay_DeterministicAcrossRuns(t *testing.T) {
	first := runReplay(t)
	second := runReplay(t)

	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay is not deterministic:\nrun 1: %+v\nrun 2: %+v", first, second)
	}
}

// TestReplay_ProducesExpectedDecisions asserts the specific expected
// decision at each known attack point in the fixed log, not just
// "identical to itself" - this is what actually proves the burst and
// travel patterns are detected, matching AGENTS.md's replay-test bar.
func TestReplay_ProducesExpectedDecisions(t *testing.T) {
	results := runReplay(t)

	if results[0].Decision.Decision != DecisionApprove {
		t.Errorf("event 0 (ordinary swipe): Decision = %q, want %q", results[0].Decision.Decision, DecisionApprove)
	}

	// Burst events are indices 1..11 (11 swipes). The 11th swipe in the
	// burst (index 11, the last one) is the one whose running count hits
	// 11 > MaxTxLast60s=10.
	burstTrigger := results[11]
	foundVelocity := false
	for _, r := range burstTrigger.Decision.Reasons {
		if r == "velocity_spike" {
			foundVelocity = true
		}
	}
	if !foundVelocity {
		t.Errorf("burst trigger event: Reasons = %v, want velocity_spike present", burstTrigger.Decision.Reasons)
	}

	// Travel pair are the last two events.
	travelResult := results[len(results)-1]
	foundTravel := false
	for _, r := range travelResult.Decision.Reasons {
		if r == "impossible_travel" {
			foundTravel = true
		}
	}
	if !foundTravel {
		t.Errorf("travel trigger event: Reasons = %v, want impossible_travel present", travelResult.Decision.Reasons)
	}

	for i, res := range results {
		if res.DeadLettered {
			t.Errorf("event %d: unexpectedly dead-lettered", i)
		}
	}
}
