package scorer

import "testing"

func TestCheckWatermark_AcceptsInOrderEvent(t *testing.T) {
	profile := CardStateProfile{LastSeenTimestamp: 1_700_000_000_000}
	swipe := IngestedSwipe{Timestamp: 1_700_000_000_500} // after last-seen

	if got := CheckWatermark(profile, swipe); got != WatermarkAccept {
		t.Errorf("CheckWatermark = %v, want WatermarkAccept", got)
	}
}

func TestCheckWatermark_AcceptsFirstEventForNewCard(t *testing.T) {
	profile := CardStateProfile{} // zero value: never seen before
	swipe := IngestedSwipe{Timestamp: 1_700_000_000_000}

	if got := CheckWatermark(profile, swipe); got != WatermarkAccept {
		t.Errorf("CheckWatermark = %v, want WatermarkAccept", got)
	}
}

func TestCheckWatermark_AcceptsSlightlyLateEventWithinWindow(t *testing.T) {
	profile := CardStateProfile{LastSeenTimestamp: 1_700_000_000_000}
	swipe := IngestedSwipe{Timestamp: 1_700_000_000_000 - 5_000} // 5s late

	if got := CheckWatermark(profile, swipe); got != WatermarkAccept {
		t.Errorf("CheckWatermark = %v, want WatermarkAccept", got)
	}
}

func TestCheckWatermark_DeadLettersEventBeyondWindow(t *testing.T) {
	profile := CardStateProfile{LastSeenTimestamp: 1_700_000_000_000}
	swipe := IngestedSwipe{Timestamp: 1_700_000_000_000 - 5*60*1000} // 5min late

	if got := CheckWatermark(profile, swipe); got != WatermarkDeadLetter {
		t.Errorf("CheckWatermark = %v, want WatermarkDeadLetter", got)
	}
}
