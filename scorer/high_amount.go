package scorer

import "fmt"

// CheckHighAmount fires when a swipe's amount exceeds thresholdCents.
// Strictly greater than: a swipe exactly at the threshold is not itself
// anomalous, it's the boundary.
func CheckHighAmount(swipe IngestedSwipe, thresholdCents int64) *FraudSignal {
	if swipe.AmountCents <= thresholdCents {
		return nil
	}
	return &FraudSignal{
		SignalType: "high_amount",
		Severity:   "medium",
		Details:    fmt.Sprintf("amount_cents=%d exceeds threshold_cents=%d", swipe.AmountCents, thresholdCents),
	}
}
